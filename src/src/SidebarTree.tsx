import { useI18n } from "./i18n";
import { useState } from "react";
import { useDraggable, useDroppable } from "@dnd-kit/core";
import { ChevronDown, ChevronRight, Folder, FolderOpen, LockKeyhole, Pin, UnlockKeyhole } from "lucide-react";
import { BranchSource } from "./BranchSource";
import { GenerationIndicator } from "./GenerationIndicator";
import { buildConversationTree, folderMoveDestination, type ConversationMeta, type ConversationNode, type FolderEntry } from "./model";

type ConversationDrag={kind:"conversation";id:string;title:string};
type FolderDrag={kind:"folder";path:string;title:string};
export type SidebarDrag=ConversationDrag|FolderDrag;
export function TreeItem({node,active,unlockedId,runningIds,select,menu,parents,openParent,draggable=true}:{node:ConversationNode;active:string;unlockedId:string|null;runningIds:Set<string>;select:(id:string)=>void;menu:(event:React.MouseEvent,id:string)=>void;parents:Map<string,ConversationMeta>;openParent:(parent:ConversationMeta,messageId:string|null)=>void;draggable?:boolean}){
  const {t}=useI18n();
  const [open,setOpen]=useState(false);
  const drag=useDraggable({id:`conversation:${node.id}`,data:{kind:"conversation",id:node.id,title:node.title} satisfies ConversationDrag,disabled:!draggable});
  return <div className="tree-item">
    <div ref={drag.setNodeRef} className={`conversation-row ${node.parent_conversation_id?"branch-row":""} ${active===node.id?"active":""} ${drag.isDragging?"dragging":""}`} onClick={()=>select(node.id)} onContextMenu={event=>menu(event,node.id)} {...drag.listeners} {...drag.attributes}>
      <button className="disclosure" onClick={event=>{event.stopPropagation();setOpen(value=>!value)}} disabled={!node.children.length}>{node.children.length ? (open ? <ChevronDown/> : <ChevronRight/>) : <span/>}</button>
      <span className="conversation-main"><span className="conversation-title">{node.title}</span>{node.parent_conversation_id && <BranchSource branch={node} parent={parents.get(node.parent_conversation_id)} openParent={openParent}/>}</span>
      {runningIds.has(node.id) && <GenerationIndicator/>}{node.encrypted && (node.id===unlockedId||runningIds.has(node.id) ? <UnlockKeyhole className="meta-icon" role="img" aria-label={t("Unlocked conversation")}/> : <LockKeyhole className="meta-icon" role="img" aria-label={t("Locked conversation")}/>)}{node.pinned&&!node.archived && <Pin className="meta-icon"/>}
    </div>
    {open&&node.children.length>0 && <div className="tree-children">{node.children.map(child=><TreeItem key={child.id} node={child} active={active} unlockedId={unlockedId} runningIds={runningIds} select={select} menu={menu} parents={parents} openParent={openParent} draggable={draggable}/>)}</div>}
  </div>;
}

export type FolderNode=FolderEntry&{children:FolderNode[]};
export function buildFolderTree(folders:FolderEntry[]):FolderNode[]{
  const nodes=new Map(folders.map(folder=>[folder.path,{...folder,children:[]} as FolderNode]));
  const roots:FolderNode[]=[];
  for(const folder of folders){const node=nodes.get(folder.path)!;const split=folder.path.lastIndexOf("/");const parent=split<0?null:nodes.get(folder.path.slice(0,split));if(parent)parent.children.push(node);else roots.push(node)}
  const sort=(values:FolderNode[])=>{values.sort((a,b)=>a.name.localeCompare(b.name));values.forEach(value=>sort(value.children))};sort(roots);return roots;
}
export function remapFolderPath(path:string,from:string,to:string){return path===from?to:path.startsWith(`${from}/`)?`${to}${path.slice(from.length)}`:path}
export function FolderTreeItem({node,items,sortMode,active,unlockedId,runningIds,activeDrag,selected,select,selectFolder,menuConversation,menuFolder,parents,openParent}:{node:FolderNode;items:ConversationMeta[];sortMode:"updated"|"created"|"title";active:string;unlockedId:string|null;runningIds:Set<string>;activeDrag:SidebarDrag|null;selected:string;select:(id:string)=>void;selectFolder:(path:string)=>void;menuConversation:(event:React.MouseEvent,id:string)=>void;menuFolder:(event:React.MouseEvent,path:string)=>void;parents:Map<string,ConversationMeta>;openParent:(parent:ConversationMeta,messageId:string|null)=>void}){
  const {t}=useI18n();
  const [open,setOpen]=useState(false);const conversations=buildConversationTree(items.filter(item=>item.folder===node.path),sortMode);const hasChildren=!!node.children.length||!!conversations.length;
  const drop=useDroppable({id:`folder:${node.path}`,data:{path:node.path}});
  const drag=useDraggable({id:`folder-drag:${node.path}`,data:{kind:"folder",path:node.path,title:node.name} satisfies FolderDrag});
  const canDrop=activeDrag?.kind!=="folder"||folderMoveDestination(activeDrag.path,node.path)!==null;
  return <div className="tree-item"><div ref={element=>{drop.setNodeRef(element);drag.setNodeRef(element)}} className={`folder-row ${selected===node.path?"selected":""} ${drop.isOver&&canDrop?"drop-target":""} ${drag.isDragging?"dragging":""}`} onClick={()=>selectFolder(node.path)} onContextMenu={event=>menuFolder(event,node.path)} {...drag.listeners} {...drag.attributes}>
    <button className="disclosure" onClick={event=>{event.stopPropagation();setOpen(value=>!value)}} disabled={!hasChildren}>{hasChildren ? (open ? <ChevronDown/> : <ChevronRight/>) : <span/>}</button><Folder/><span>{node.name}</span>
  </div>{open&&hasChildren && <div className="tree-children">{node.children.map(child=><FolderTreeItem key={child.path} node={child} items={items} sortMode={sortMode} active={active} unlockedId={unlockedId} runningIds={runningIds} activeDrag={activeDrag} selected={selected} select={select} selectFolder={selectFolder} menuConversation={menuConversation} menuFolder={menuFolder} parents={parents} openParent={openParent}/>)}{conversations.map(conversation=><TreeItem key={conversation.id} node={conversation} active={active} unlockedId={unlockedId} runningIds={runningIds} select={select} menu={menuConversation} parents={parents} openParent={openParent}/>)}</div>}</div>;
}

export function ChatsRoot({open,selected,select,menu}:{open:boolean;selected:boolean;select:()=>void;menu:(event:React.MouseEvent)=>void}){
  const {t}=useI18n();
  const drop=useDroppable({id:"folder:__chats_root__",data:{path:""}});
  return <button ref={drop.setNodeRef} className={`folder-root chats-root ${selected?"selected":""} ${drop.isOver?"drop-target":""}`} aria-expanded={open} onClick={select} onContextMenu={menu}><FolderOpen/>{t("Chats")}{open ? <ChevronDown className="chats-chevron"/> : <ChevronRight className="chats-chevron"/>}</button>;
}

export function PinnedSection({items,active,unlockedId,runningIds,select,menu,parents,openParent}:{items:ConversationMeta[];active:string;unlockedId:string|null;runningIds:Set<string>;select:(id:string)=>void;menu:(event:React.MouseEvent,id:string)=>void;parents:Map<string,ConversationMeta>;openParent:(parent:ConversationMeta,messageId:string|null)=>void}){
  const {t}=useI18n();
  const [open,setOpen]=useState(true);
  return <section className="pinned-section" aria-label={t("Pinned conversations")}><button className="folder-root pinned-root" aria-expanded={open} onClick={()=>setOpen(value=>!value)}><Pin/>{t("Pinned")}{open ? <ChevronDown className="pinned-chevron"/> : <ChevronRight className="pinned-chevron"/>}</button>{open && <div className="pinned-items">{items.map(item=><TreeItem key={item.id} node={{...item,children:[]}} active={active} unlockedId={unlockedId} runningIds={runningIds} select={select} menu={menu} parents={parents} openParent={openParent}/>)}</div>}</section>;
}
