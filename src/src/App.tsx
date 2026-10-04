import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { DndContext, DragOverlay, PointerSensor, pointerWithin, useDraggable, useDroppable, useSensor, useSensors, type DragEndEvent, type DragStartEvent } from "@dnd-kit/core";
import { MarkdownContent } from "./MarkdownContent";
import { Archive, ArchiveRestore, Bot, CheckSquare, Download, GitBranch, ChevronDown, ChevronRight, Copy, FileText, Folder, FolderOpen, FolderPlus, LockKeyhole, UnlockKeyhole, MessageSquarePlus, Moon, Palette, PanelLeftClose, PanelLeftOpen, Paperclip, Pencil, Pin, RotateCcw, Search, Send, Settings, Sparkles, Square, Sun, Tag, Trash2, Type, Upload, User, X } from "lucide-react";
import { api, events, type MenuAction, type ThinkingOptions } from "./api";
import { appearanceDefaults, appearanceVariables, fontOptions, resolvedMode, type ColorMode, type FontId } from "./appearance";
import { buildConversationTree, createConversationDraft, displayDate, draftHasChanges, errorMessage, estimatedTokens, folderMoveDestination, visibleMessages, withEditedMessage, type AppSettings, type Attachment, type Conversation, type ConversationMeta, type ConversationNode, type FolderEntry, type Message, type ProviderKind, type SettingsInput } from "./model";
import { themeOptions } from "./themes";
import { mergeModelCatalogs } from "./services/providerModels";
import { useConversationSearch } from "./hooks/useConversationSearch";
import { ProviderSettings } from "./ProviderSettings";
import { TagEditor, tagCatalog, tagKey } from "./TagEditor";
import { BranchSource } from "./BranchSource";
import { ContextPanel } from "./ContextPanel";
import { ModelPicker } from "./ModelPicker";
import { ThinkingPicker } from "./ThinkingPicker";
import { SendActions, type SendAction } from "./SendActions";
import { ConversationToolbox } from "./ConversationToolbox";
import { ReferenceDialog, type ReferenceKind } from "./ReferenceDialog";
import { readWorkspaceState, writeWorkspaceState } from "./workspaceState";
import { preferredThinkingMode, rememberThinkingMode, withPreferredThinkingMode } from "./modelThinkingPreferences";

const defaultCompactPrompt="Summarize the selected conversation range faithfully. Preserve decisions, constraints, unresolved questions, important facts, file paths, commands, and next steps. Remove repetition and conversational filler. Do not invent information.";
const sidebarWidthKey="chatmark-sidebar-width";
const sidebarVisibleKey="chatmark-sidebar-visible";
const defaultSidebarWidth=290;
const loadSidebarWidth=()=>{const width=Number(localStorage.getItem(sidebarWidthKey));return Number.isFinite(width)&&width>=240?width:defaultSidebarWidth};
const loadSidebarVisible=()=>localStorage.getItem(sidebarVisibleKey)!=="false";
function Modal({title,children,close,wide=false}:{title:string;children:React.ReactNode;close:()=>void;wide?:boolean}){
  return <div className="modal-backdrop" onMouseDown={event=>event.target===event.currentTarget&&close()}><section className={`modal ${wide?"settings-modal":""}`}><header><h2>{title}</h2><button className="icon" onClick={close}><X/></button></header>{children}</section></div>;
}

function NewFolderDialog({parent,busy,submit,close}:{parent:string;busy:boolean;submit:(name:string)=>void;close:()=>void}){
  const [name,setName]=useState("");
  useEffect(()=>{const keydown=(event:KeyboardEvent)=>{if(event.key==="Escape"&&!busy)close()};window.addEventListener("keydown",keydown);return()=>window.removeEventListener("keydown",keydown)},[busy,close]);
  return <div className="modal-backdrop" role="presentation" onMouseDown={event=>event.target===event.currentTarget&&close()}>
    <section className="path-modal" role="dialog" aria-modal="true" aria-label="New folder">
      <h3>New folder</h3><form onSubmit={event=>{event.preventDefault();if(name.trim())submit(name.trim())}}>
        <label className="dialog-field"><span>Name</span><input autoFocus value={name} onChange={event=>setName(event.target.value)} disabled={busy}/></label>
        {parent&&<p className="dialog-location">Inside {parent}</p>}
        <div className="modal-actions"><button type="button" onClick={close} disabled={busy}>Cancel</button><button className="primary" type="submit" disabled={busy||!name.trim()}>{busy?"Creating…":"Confirm"}</button></div>
      </form>
    </section>
  </div>;
}

function WorkspaceDialog({settings,busy,create,openWorkspace,forget,show,close}:{settings:AppSettings;busy:boolean;create:(parent:string,name:string)=>Promise<void>;openWorkspace:(path:string)=>Promise<void>;forget:(path:string)=>Promise<void>;show:(path:string)=>Promise<void>;close:()=>void}){
  const [mode,setMode]=useState<"list"|"create">("list");
  const [parent,setParent]=useState("");const [name,setName]=useState("");
  const [availability,setAvailability]=useState<Record<string,boolean>>({});
  useEffect(()=>{let active=true;void Promise.all(settings.workspace_roots.map(async path=>[path,await api.workspaceStatus(path).catch(()=>false)] as const)).then(results=>{if(active)setAvailability(Object.fromEntries(results))});return()=>{active=false}},[settings.workspace_roots]);
  return <Modal title="Workspaces" close={close}><div className="settings-body workspace-manager">
    {mode==="create"?<><p>Create a new Chatmark folder inside an existing location.</p><label className="dialog-field"><span>Location</span><div className="path-field"><input value={parent} onChange={event=>setParent(event.target.value)} placeholder="Choose a parent folder"/><button onClick={async()=>{const path=await api.chooseWorkspace(undefined,"Choose parent folder");if(path)setParent(path)}}>Choose</button></div></label><label className="dialog-field"><span>Workspace name</span><input value={name} onChange={event=>setName(event.target.value)}/></label></>:<><p>Removing a workspace from this list does not delete its files.</p>{settings.workspace_roots.map(path=><div className="workspace-manager-row" key={path}><div><strong>{path.split("/").pop()||path}{path===settings.workspace_root?" · Current":""}{availability[path]===false&&<span className="workspace-unavailable"> · Unavailable</span>}</strong><small title={path}>{path}</small></div><button disabled={busy||path===settings.workspace_root||availability[path]===false} onClick={()=>void openWorkspace(path)}>Open</button><button disabled={busy||availability[path]===false} onClick={()=>void show(path)}>Show in Finder</button><button disabled={busy||path===settings.workspace_root} onClick={()=>void forget(path)}>Remove</button></div>)}</>}
  </div><footer className="modal-footer">{mode==="create"?<><button onClick={()=>setMode("list")}>Back</button><button className="primary" disabled={busy||!parent.trim()||!name.trim()} onClick={()=>void create(parent,name)}>{busy?"Creating…":"Create Workspace"}</button></>:<><button onClick={()=>setMode("create")}>Create Workspace…</button><button onClick={()=>void openWorkspace("")}>Open Existing…</button><button onClick={close}>Done</button></>}</footer></Modal>;
}

function ConversationPasswordDialog({mode,submit,close}:{mode:"encrypt"|"unlock";submit:(password:string)=>Promise<void>;close:()=>void}){
  const [password,setPassword]=useState("");
  const [confirmation,setConfirmation]=useState("");
  const [submitting,setSubmitting]=useState(false);
  const [error,setError]=useState("");
  useEffect(()=>{const keydown=(event:KeyboardEvent)=>{if(event.key==="Escape"&&!submitting)close()};window.addEventListener("keydown",keydown);return()=>window.removeEventListener("keydown",keydown)},[submitting,close]);
  const confirm=async()=>{
    if(!password){setError("Enter a password.");return}
    if(mode==="encrypt"&&password!==confirmation){setError("Passwords do not match.");return}
    setError("");setSubmitting(true);
    try{await submit(password)}catch(e){setError(errorMessage(e))}finally{setSubmitting(false)}
  };
  const encrypting=mode==="encrypt";
  const title=encrypting?"Encrypt conversation":"Unlock conversation";
  return <div className="modal-backdrop" role="presentation" onMouseDown={event=>event.target===event.currentTarget&&!submitting&&close()}><section className="path-modal encryption-dialog" role="dialog" aria-modal="true" aria-label={title}><h3>{title}</h3><p>{encrypting?"The conversation and its copied attachments will be encrypted on disk. Keep this password safe; Chatmark cannot recover it.":"Enter the conversation password to read its messages."}</p><form onSubmit={event=>{event.preventDefault();void confirm()}}><label className="dialog-field"><span>Password</span><input autoFocus type="password" autoComplete={encrypting?"new-password":"current-password"} value={password} onChange={event=>setPassword(event.target.value)} disabled={submitting}/></label>{encrypting&&<label className="dialog-field"><span>Confirm password</span><input type="password" autoComplete="new-password" value={confirmation} onChange={event=>setConfirmation(event.target.value)} disabled={submitting}/></label>}{error&&<p className="encryption-error" role="alert">{error}</p>}<div className="modal-actions"><button type="button" onClick={close} disabled={submitting}>Cancel</button><button className="primary" type="submit" disabled={submitting||!password||(encrypting&&!confirmation)}>{submitting?(encrypting?"Encrypting…":"Unlocking…"):(encrypting?"Encrypt":"Unlock")}</button></div></form></section></div>;
}

function EncryptedBranchDialog({submit,close}:{submit:(encrypted:boolean,password:string|null)=>Promise<void>;close:()=>void}){
  const [encrypted,setEncrypted]=useState(true);
  const [password,setPassword]=useState("");
  const [confirmation,setConfirmation]=useState("");
  const [submitting,setSubmitting]=useState(false);
  const [error,setError]=useState("");
  useEffect(()=>{const keydown=(event:KeyboardEvent)=>{if(event.key==="Escape"&&!submitting)close()};window.addEventListener("keydown",keydown);return()=>window.removeEventListener("keydown",keydown)},[submitting,close]);
  const confirm=async()=>{
    if(encrypted&&!password){setError("Enter a password for the new branch.");return}
    if(encrypted&&password!==confirmation){setError("Passwords do not match.");return}
    setError("");setSubmitting(true);
    try{await submit(encrypted,encrypted?password:null)}catch(e){setError(errorMessage(e))}finally{setSubmitting(false)}
  };
  const title="Create branch";
  return <div className="modal-backdrop" role="presentation" onMouseDown={event=>event.target===event.currentTarget&&!submitting&&close()}><section className="path-modal encryption-dialog branch-dialog" role="dialog" aria-modal="true" aria-label={title}><h3>{title}</h3><p>The source conversation is encrypted. Choose how to store the new branch.</p><form onSubmit={event=>{event.preventDefault();void confirm()}}><label className="branch-encryption-choice"><input type="checkbox" checked={encrypted} onChange={event=>setEncrypted(event.target.checked)} disabled={submitting}/><span>Encrypt the new branch</span></label>{encrypted?<><p className="branch-dialog-note">The branch needs its own password. It can differ from the source password.</p><p className="branch-dialog-warning">The branch title will include text from the selected message and remain readable on disk.</p><label className="dialog-field"><span>New branch password</span><input autoFocus type="password" autoComplete="new-password" value={password} onChange={event=>setPassword(event.target.value)} disabled={submitting}/></label><label className="dialog-field"><span>Confirm password</span><input type="password" autoComplete="new-password" value={confirmation} onChange={event=>setConfirmation(event.target.value)} disabled={submitting}/></label></>:<p className="branch-dialog-warning">This branch and its copied messages and attachments will be readable on disk.</p>}{error&&<p className="encryption-error" role="alert">{error}</p>}<div className="modal-actions"><button type="button" onClick={close} disabled={submitting}>Cancel</button><button className="primary" type="submit" disabled={submitting||(encrypted&&(!password||!confirmation))}>{submitting?"Creating…":"Create branch"}</button></div></form></section></div>;
}

function SidebarFormDialog({state,folders,busy,submit,close}:{state:SidebarForm;folders:FolderEntry[];busy:boolean;submit:(value:string)=>void;close:()=>void}){
  const [value,setValue]=useState(state.value);
  const moving=state.operation==="move-conversation";
  const title=state.operation==="rename-folder"?"Rename folder":state.operation==="rename-conversation"?"Rename conversation":"Move to folder";
  useEffect(()=>{const keydown=(event:KeyboardEvent)=>{if(event.key==="Escape"&&!busy)close()};window.addEventListener("keydown",keydown);return()=>window.removeEventListener("keydown",keydown)},[busy,close]);
  return <div className="modal-backdrop" role="presentation" onMouseDown={event=>event.target===event.currentTarget&&close()}><section className="path-modal" role="dialog" aria-modal="true" aria-label={title}><h3>{title}</h3><form onSubmit={event=>{event.preventDefault();if(moving||value.trim())submit(value.trim())}}><label className="dialog-field"><span>{moving?"Destination":"Name"}</span>{moving?<select autoFocus value={value} onChange={event=>setValue(event.target.value)} disabled={busy}><option value="">Chats</option>{folders.map(folder=><option key={folder.path} value={folder.path}>{folder.path}</option>)}</select>:<input autoFocus value={value} onChange={event=>setValue(event.target.value)} disabled={busy}/>}</label><div className="modal-actions"><button type="button" onClick={close} disabled={busy}>Cancel</button><button className="primary" type="submit" disabled={busy||(!moving&&!value.trim())}>{busy?"Saving…":"Confirm"}</button></div></form></section></div>;
}

type ConversationDrag={kind:"conversation";id:string;title:string};
type FolderDrag={kind:"folder";path:string;title:string};
type SidebarDrag=ConversationDrag|FolderDrag;
type SidebarMenuTarget={kind:"root"|"folder"|"conversation";path:string;x:number;y:number};
type SidebarForm={operation:"rename-folder"|"rename-conversation"|"move-conversation";path:string;value:string};
type TrashTarget={kind:"folder"|"conversation";path:string;name:string};
type PendingImage={id:string;name:string;mimeType:string;data:string};
const imageTypes=new Set(["image/png","image/jpeg","image/webp","image/gif"]);
function readImage(file:File):Promise<PendingImage>{
  if(!imageTypes.has(file.type))return Promise.reject(new Error("Use a PNG, JPEG, WebP, or GIF image."));
  if(file.size>10_000_000)return Promise.reject(new Error("Image is too large (maximum 10 MB)."));
  return new Promise((resolve,reject)=>{const reader=new FileReader();reader.onerror=()=>reject(new Error("Could not read the pasted image."));reader.onload=()=>{const result=String(reader.result||"");const data=result.split(",",2)[1];if(!data){reject(new Error("Could not read the pasted image."));return}resolve({id:crypto.randomUUID(),name:file.name||"Pasted image",mimeType:file.type,data})};reader.readAsDataURL(file)});
}
function TreeItem({node,active,unlockedId,select,menu,parents,openParent,draggable=true}:{node:ConversationNode;active:string;unlockedId:string|null;select:(id:string)=>void;menu:(event:React.MouseEvent,id:string)=>void;parents:Map<string,ConversationMeta>;openParent:(parent:ConversationMeta,messageId:string|null)=>void;draggable?:boolean}){
  const [open,setOpen]=useState(false);
  const drag=useDraggable({id:`conversation:${node.id}`,data:{kind:"conversation",id:node.id,title:node.title} satisfies ConversationDrag,disabled:!draggable});
  return <div className="tree-item">
    <div ref={drag.setNodeRef} className={`conversation-row ${node.parent_conversation_id?"branch-row":""} ${active===node.id?"active":""} ${drag.isDragging?"dragging":""}`} onClick={()=>select(node.id)} onContextMenu={event=>menu(event,node.id)} {...drag.listeners} {...drag.attributes}>
      <button className="disclosure" onClick={event=>{event.stopPropagation();setOpen(value=>!value)}} disabled={!node.children.length}>{node.children.length?(open?<ChevronDown/>:<ChevronRight/>):<span/>}</button>
      <span className="conversation-main"><span className="conversation-title">{node.title}</span>{node.parent_conversation_id&&<BranchSource branch={node} parent={parents.get(node.parent_conversation_id)} openParent={openParent}/>}</span>
      {node.encrypted&&(node.id===unlockedId?<UnlockKeyhole className="meta-icon" role="img" aria-label="Unlocked conversation"/>:<LockKeyhole className="meta-icon" role="img" aria-label="Locked conversation"/>)}{node.pinned&&!node.archived&&<Pin className="meta-icon"/>}
    </div>
    {open&&node.children.length>0&&<div className="tree-children">{node.children.map(child=><TreeItem key={child.id} node={child} active={active} unlockedId={unlockedId} select={select} menu={menu} parents={parents} openParent={openParent} draggable={draggable}/>)}</div>}
  </div>;
}

type FolderNode=FolderEntry&{children:FolderNode[]};
function buildFolderTree(folders:FolderEntry[]):FolderNode[]{
  const nodes=new Map(folders.map(folder=>[folder.path,{...folder,children:[]} as FolderNode]));
  const roots:FolderNode[]=[];
  for(const folder of folders){const node=nodes.get(folder.path)!;const split=folder.path.lastIndexOf("/");const parent=split<0?null:nodes.get(folder.path.slice(0,split));if(parent)parent.children.push(node);else roots.push(node)}
  const sort=(values:FolderNode[])=>{values.sort((a,b)=>a.name.localeCompare(b.name));values.forEach(value=>sort(value.children))};sort(roots);return roots;
}
function remapFolderPath(path:string,from:string,to:string){return path===from?to:path.startsWith(`${from}/`)?`${to}${path.slice(from.length)}`:path}
function FolderTreeItem({node,items,sortMode,active,unlockedId,activeDrag,selected,select,selectFolder,menuConversation,menuFolder,parents,openParent}:{node:FolderNode;items:ConversationMeta[];sortMode:"updated"|"created"|"title";active:string;unlockedId:string|null;activeDrag:SidebarDrag|null;selected:string;select:(id:string)=>void;selectFolder:(path:string)=>void;menuConversation:(event:React.MouseEvent,id:string)=>void;menuFolder:(event:React.MouseEvent,path:string)=>void;parents:Map<string,ConversationMeta>;openParent:(parent:ConversationMeta,messageId:string|null)=>void}){
  const [open,setOpen]=useState(false);const conversations=buildConversationTree(items.filter(item=>item.folder===node.path),sortMode);const hasChildren=!!node.children.length||!!conversations.length;
  const drop=useDroppable({id:`folder:${node.path}`,data:{path:node.path}});
  const drag=useDraggable({id:`folder-drag:${node.path}`,data:{kind:"folder",path:node.path,title:node.name} satisfies FolderDrag});
  const canDrop=activeDrag?.kind!=="folder"||folderMoveDestination(activeDrag.path,node.path)!==null;
  return <div className="tree-item"><div ref={element=>{drop.setNodeRef(element);drag.setNodeRef(element)}} className={`folder-row ${selected===node.path?"selected":""} ${drop.isOver&&canDrop?"drop-target":""} ${drag.isDragging?"dragging":""}`} onClick={()=>selectFolder(node.path)} onContextMenu={event=>menuFolder(event,node.path)} {...drag.listeners} {...drag.attributes}>
    <button className="disclosure" onClick={event=>{event.stopPropagation();setOpen(value=>!value)}} disabled={!hasChildren}>{hasChildren?(open?<ChevronDown/>:<ChevronRight/>):<span/>}</button><Folder/><span>{node.name}</span>
  </div>{open&&hasChildren&&<div className="tree-children">{node.children.map(child=><FolderTreeItem key={child.path} node={child} items={items} sortMode={sortMode} active={active} unlockedId={unlockedId} activeDrag={activeDrag} selected={selected} select={select} selectFolder={selectFolder} menuConversation={menuConversation} menuFolder={menuFolder} parents={parents} openParent={openParent}/>)}{conversations.map(conversation=><TreeItem key={conversation.id} node={conversation} active={active} unlockedId={unlockedId} select={select} menu={menuConversation} parents={parents} openParent={openParent}/>)}</div>}</div>;
}

function ChatsRoot({selected,select,menu}:{selected:boolean;select:()=>void;menu:(event:React.MouseEvent)=>void}){
  const drop=useDroppable({id:"folder:__chats_root__",data:{path:""}});
  return <button ref={drop.setNodeRef} className={`folder-root ${selected?"selected":""} ${drop.isOver?"drop-target":""}`} onClick={select} onContextMenu={menu}><FolderOpen/>Chats</button>;
}

function PinnedSection({items,active,unlockedId,select,menu,parents,openParent}:{items:ConversationMeta[];active:string;unlockedId:string|null;select:(id:string)=>void;menu:(event:React.MouseEvent,id:string)=>void;parents:Map<string,ConversationMeta>;openParent:(parent:ConversationMeta,messageId:string|null)=>void}){
  const [open,setOpen]=useState(true);
  return <section className="pinned-section" aria-label="Pinned conversations"><button className="folder-root pinned-root" aria-expanded={open} onClick={()=>setOpen(value=>!value)}><Pin/>Pinned{open?<ChevronDown className="pinned-chevron"/>:<ChevronRight className="pinned-chevron"/>}</button>{open&&<div className="pinned-items">{items.map(item=><TreeItem key={item.id} node={{...item,children:[]}} active={active} unlockedId={unlockedId} select={select} menu={menu} parents={parents} openParent={openParent}/>)}</div>}</section>;
}

function ImageAttachment({conversationId,attachment}:{conversationId:string;attachment:Attachment}){
  const [source,setSource]=useState("");
  useEffect(()=>{let active=true;void api.readImageAttachment(conversationId,attachment.id).then(value=>{if(active)setSource(value)}).catch(()=>{});return()=>{active=false}},[conversationId,attachment.id]);
  return source?<img className="message-image" src={source} alt={attachment.name}/>:<span className="chip">{attachment.name}</span>;
}
function MessageCard({message,conversationId,selected,editing,editingBusy,streaming,readOnly,onEditingChange,onEditingSave,onEditingCancel,onSelect,onEdit,onDelete,onFork,onRestore,onContinue,onRegenerate}:{message:Message;conversationId?:string;selected?:boolean;editing?:string;editingBusy?:boolean;streaming?:boolean;readOnly?:boolean;onEditingChange?:(content:string)=>void;onEditingSave?:()=>void;onEditingCancel?:()=>void;onSelect?:()=>void;onEdit:()=>void;onDelete:()=>void;onFork:()=>void;onRestore?:()=>void;onContinue?:()=>void;onRegenerate?:()=>void}){
  const editorRef=useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(()=>{const editor=editorRef.current;if(!editor||editing===undefined)return;editor.style.height="auto";editor.style.height=`${editor.scrollHeight}px`},[editing]);
  const roleIcon=message.role==="user"?<User/>:message.role==="assistant"?<Bot/>:message.role==="summary"?<Sparkles/>:<FileText/>;
  return <article data-message-id={message.id} className={`message message-${message.role} ${selected?"compact-selected":""} ${editing!==undefined?"message-editing":""}`}>
    <div className="message-rail"><span className="avatar">{roleIcon}</span><span className="rail-line"/></div>
    <div className="message-main"><header><strong>{message.role[0].toUpperCase()+message.role.slice(1)}</strong><span>{displayDate(message.created_at)}</span>{message.model&&<span className="chip">{message.model}</span>}{message.role==="summary"&&message.input_tokens!=null&&<span className="chip" title={`${message.summary_edits?.length||0} manual summary edits`}>~{message.input_tokens} → ~{message.output_tokens} tokens</span>}{message.inconsistent&&<span className="chip warning">Earlier history changed</span>}</header>
      {!!message.reasoning&&<details className="reasoning-block" open={streaming||undefined}><summary><ChevronRight/><span>{streaming&&!message.content?"Thinking…":"Thinking"}</span></summary><div className="markdown"><MarkdownContent>{message.reasoning}</MarkdownContent></div></details>}
      {editing!==undefined?<div className="inline-message-editor"><textarea ref={editorRef} autoFocus value={editing} onChange={event=>onEditingChange?.(event.target.value)} onKeyDown={event=>{if(event.key==="Escape")onEditingCancel?.();if(event.key==="Enter"&&(event.metaKey||event.ctrlKey)){event.preventDefault();onEditingSave?.()}}}/><div><span>Markdown · ⌘ Enter to save</span><button onClick={onEditingCancel}>Cancel</button><button className="primary" disabled={editingBusy} onClick={onEditingSave}>{editingBusy?"Saving…":"Save"}</button></div></div>:<div className="markdown"><MarkdownContent>{message.content}</MarkdownContent></div>}
      {message.error&&<p className="warning">Generation failed: {message.error}</p>}
      {!!message.attachments.length&&<div className="attachments">{message.attachments.map(item=>item.copied&&/\.(png|jpe?g|webp|gif)$/i.test(item.name)&&conversationId?<ImageAttachment key={item.id} conversationId={conversationId} attachment={item}/>:<span className="chip" key={item.id}>{item.name}</span>)}</div>}
      {editing===undefined&&<footer className="message-footer"><div className="message-actions">{!streaming&&<><button onClick={()=>navigator.clipboard.writeText(message.content)}><Copy/>Copy</button>{!readOnly&&<>{onSelect&&<button onClick={onSelect}><CheckSquare/>{selected?"Selected":"Compact"}</button>}{onRestore&&<button onClick={onRestore}><RotateCcw/>Restore range</button>}{onContinue&&<button onClick={onContinue}><Send/>Continue</button>}{onRegenerate&&<button onClick={onRegenerate}><RotateCcw/>Regenerate</button>}<button onClick={onEdit}><Pencil/>Edit</button><button onClick={onFork}><GitBranch/>Branch</button><button onClick={onDelete}><Trash2/>Delete</button></>}</>}</div>{(message.role==="assistant"||message.role==="summary")&&message.tokens_per_second!=null&&<span className="generation-speed" title={message.output_tokens!=null?`${message.output_tokens.toLocaleString()} generated tokens`:"Generation speed"}>{message.tokens_per_second.toFixed(1)} tok/s</span>}</footer>}
    </div>
  </article>;
}

function SettingsDialog({value,availableModels,preview,save,close,manageWorkspaces}:{value:AppSettings;availableModels:Record<string,string[]>;preview:(value:SettingsInput)=>void;save:(value:SettingsInput)=>void;close:()=>void;manageWorkspaces:()=>void}){
  const [section,setSection]=useState<"general"|"appearance"|"themes"|"providers"|"compact">("general");
  const [draft,setDraft]=useState<SettingsInput>({...value,providers:value.providers.map(provider=>({...provider,api_key:"",remove_api_key:false}))});
  const change=<Key extends keyof SettingsInput>(key:Key,value:SettingsInput[Key])=>{const next={...draft,[key]:value};setDraft(next);preview(next)};
  const resetAppearance=()=>{const next={...draft,...appearanceDefaults};setDraft(next);preview(next)};
  return <Modal title="Settings" close={close} wide><div className="settings-layout"><nav className="settings-nav" aria-label="Settings sections">
    <button className={section==="general"?"selected":""} onClick={()=>setSection("general")}><FolderOpen/>General</button>
    <button className={section==="appearance"?"selected":""} onClick={()=>setSection("appearance")}><Type/>Appearance</button>
    <button className={section==="themes"?"selected":""} onClick={()=>setSection("themes")}><Palette/>Themes</button>
    <button className={section==="providers"?"selected":""} onClick={()=>setSection("providers")}><Bot/>Providers</button>
    <button className={section==="compact"?"selected":""} onClick={()=>setSection("compact")}><Sparkles/>Compact</button>
  </nav><div className="settings-body">
    {section==="general"&&<><div className="settings-title"><h3>General</h3><p>Workspace and portable settings backup.</p></div><section><h3>Workspace</h3><p title={value.workspace_root}>{value.workspace_root}</p><button onClick={manageWorkspaces}><FolderOpen/>Manage workspaces…</button><p>Chats remain portable Markdown files and can be synchronized with your own Git repository.</p></section><section><h3>Settings backup</h3><button onClick={async()=>{const directory=await api.chooseExportFolder();if(directory)window.alert(`Exported without API keys to ${await api.exportSettings(directory)}`)}}><Upload/>Export without secrets</button></section></>}
    {section==="appearance"&&<>
      <div className="settings-title"><h3>Appearance</h3><p>Fonts and dimensions adapted from Plainmark.</p></div>
      <div className="setting-group"><span>Color mode</span><div className="settings-segmented">{([['system','System'],['light','Day'],['dark','Night']] as Array<[ColorMode,string]>).map(([id,label])=><button key={id} className={draft.color_mode===id?"selected":""} onClick={()=>change("color_mode",id)}>{label}</button>)}</div></div>
      <div className="setting-row"><span><strong>Interface font</strong><small>Sidebar and controls</small></span><div className="setting-controls"><select value={draft.ui_font} onChange={e=>change("ui_font",e.target.value as FontId)}>{fontOptions.map(option=><option key={option.id} value={option.id}>{option.label}</option>)}</select><select value={draft.sidebar_font_size} onChange={e=>change("sidebar_font_size",Number(e.target.value))}>{Array.from({length:11},(_,i)=>i+11).map(size=><option key={size} value={size}>{size} px</option>)}</select></div></div>
      <div className="setting-row"><span><strong>Reading font</strong><small>Messages and Markdown</small></span><div className="setting-controls"><select value={draft.reading_font} onChange={e=>change("reading_font",e.target.value as FontId)}>{fontOptions.map(option=><option key={option.id} value={option.id}>{option.label}</option>)}</select><select value={draft.content_font_size} onChange={e=>change("content_font_size",Number(e.target.value))}>{Array.from({length:14},(_,i)=>i+13).map(size=><option key={size} value={size}>{size} px</option>)}</select></div></div>
      <label className="setting-slider"><span><strong>Conversation width</strong><output>{draft.content_width}px</output></span><input type="range" min="560" max="1400" step="20" value={draft.content_width} onChange={e=>change("content_width",Number(e.target.value))}/></label>
      <div className="appearance-reset"><button onClick={resetAppearance}>Reset appearance</button></div>
    </>}
    {section==="themes"&&<><div className="settings-title"><h3>Themes</h3><p>Original Plainmark palettes for Day and Night modes.</p></div>{([['day_theme','Day theme','light'],['night_theme','Night theme','dark']] as const).map(([key,label,mode])=><section className="theme-section" key={key}><div className="theme-section-heading"><h4>{label}</h4></div><div className="theme-grid">{themeOptions.map(option=><button key={option.id} className={`theme-card ${draft[key]===option.id?"selected":""}`} onClick={()=>{const next={...draft,[key]:option.id};setDraft(next);preview({...next,color_mode:mode})}}><span className="theme-swatches">{option[mode==="light"?"day":"night"].map(color=><i key={color} style={{background:color}}/>)}</span><strong>{option.label}</strong>{draft[key]===option.id&&<span>✓</span>}</button>)}</div></section>)}</>}
    {section==="providers"&&<ProviderSettings draft={draft} saved={value.providers} availableModels={availableModels} onChange={setDraft}/>}
    {section==="compact"&&<><div className="settings-title section-title"><div><h3>Compact</h3><p>Global prompt used for future context compaction.</p></div><button onClick={()=>setDraft({...draft,compact_prompt:defaultCompactPrompt})}>Restore default</button></div><textarea rows={10} value={draft.compact_prompt} onChange={e=>setDraft({...draft,compact_prompt:e.target.value})}/></>}
  </div></div><footer className="modal-footer"><button onClick={close}>Cancel</button><button className="primary" onClick={()=>save(draft)}>Save settings</button></footer></Modal>;
}

export function App(){
  const [settings,setSettings]=useState<AppSettings|null>(null);
  const [settingsRevision,setSettingsRevision]=useState(0);
  const settingsRef=useRef<AppSettings|null>(null);settingsRef.current=settings;
  const [availableModels,setAvailableModels]=useState<Record<string,string[]>>({});
  const [settingsPreview,setSettingsPreview]=useState<AppSettings|null>(null);const [systemDark,setSystemDark]=useState(()=>window.matchMedia("(prefers-color-scheme: dark)").matches);
  const [colorModeOverride,setColorModeOverride]=useState<"light"|"dark"|null>(null);
  const [items,setItems]=useState<ConversationMeta[]>([]);
  const [folders,setFolders]=useState<FolderEntry[]>([]);const [selectedFolder,setSelectedFolder]=useState("");
  const [conversation,setConversation]=useState<Conversation|null>(null);
  const [thinkingOptions,setThinkingOptions]=useState<{key:string;value:ThinkingOptions}|null>(null);
  const [modelPinning,setModelPinning]=useState(false);
  const [activeId,setActiveId]=useState(localStorage.getItem("chatmark-active-conversation")||"");
  const messagesRef=useRef<HTMLDivElement>(null);
  const pendingMessageJump=useRef<{conversationId:string;messageId:string}|null>(null);
  const [search,setSearch]=useState(""); const searchRef=useRef<HTMLInputElement>(null);
  const [selectedTag,setSelectedTag]=useState<string|null>(null);const [tagsOpen,setTagsOpen]=useState(false);
  const [archiveView,setArchiveView]=useState(false); const [settingsOpen,setSettingsOpen]=useState(false);
  const [workspaceDialogOpen,setWorkspaceDialogOpen]=useState(false);
  const [encryptDialogOpen,setEncryptDialogOpen]=useState(false);
  const [unlockTarget,setUnlockTarget]=useState<{id:string;title:string}|null>(null);
  const [lockedTarget,setLockedTarget]=useState<{id:string;title:string}|null>(null);
  const [pendingBranch,setPendingBranch]=useState<string|null>(null);
  const [folderDialogOpen,setFolderDialogOpen]=useState(false);const [folderBusy,setFolderBusy]=useState(false);
  const [sidebarMenu,setSidebarMenu]=useState<SidebarMenuTarget|null>(null);const [sidebarForm,setSidebarForm]=useState<SidebarForm|null>(null);const [trashTarget,setTrashTarget]=useState<TrashTarget|null>(null);
  const [composer,setComposer]=useState(""); const [sendAction,setSendAction]=useState<SendAction>("send"); const [busy,setBusy]=useState(false); const [error,setError]=useState("");
  const [pendingAttachments,setPendingAttachments]=useState<Attachment[]>([]);
  const [pendingImages,setPendingImages]=useState<PendingImage[]>([]);
  const [referenceDialogOpen,setReferenceDialogOpen]=useState(false);
  const [streamText,setStreamText]=useState("");const [streamReasoning,setStreamReasoning]=useState(""); const [streamCharacters,setStreamCharacters]=useState(0);const streamStartedAt=useRef<number|null>(null);const [generatingId,setGeneratingId]=useState("");
  const [contextOpen,setContextOpen]=useState(false); const [sidebarOpen,setSidebarOpen]=useState(loadSidebarVisible);const [sidebarWidth,setSidebarWidth]=useState(loadSidebarWidth);
  const [systemOpen,setSystemOpen]=useState(false);const [tagsDialogOpen,setTagsDialogOpen]=useState(false);const [tagsDialogTarget,setTagsDialogTarget]=useState<Conversation|null>(null);const [detailTags,setDetailTags]=useState<string[]>([]);
  const [compactSelection,setCompactSelection]=useState<string[]>([]);const [compacting,setCompacting]=useState(false);
  const [compactModelChoice,setCompactModelChoice]=useState<{conversationId:string;workspace:number;providerId:string;model:string}|null>(null);
  const [undoSnapshot,setUndoSnapshot]=useState<Conversation|null>(null);const [sortMode,setSortMode]=useState<"updated"|"created"|"title">("updated");
  useEffect(()=>{if(!undoSnapshot)return;const timer=window.setTimeout(()=>setUndoSnapshot(null),8000);return()=>window.clearTimeout(timer)},[undoSnapshot]);
  const [editingMessage,setEditingMessage]=useState<Pick<Message,"id"|"content"|"role">|null>(null);
  const [activeDrag,setActiveDrag]=useState<SidebarDrag|null>(null);
  const externalConsent=useRef(new Set<string>());
  const refreshingModels=useRef(false);const lastModelRefresh=useRef(0);
  const workspaceVersion=useRef(0);const loadSequence=useRef(0);const listSequence=useRef(0);
  const activeIdRef=useRef(activeId);
  const operationSequence=useRef(0);
  const activeOperation=useRef<{workspace:number;conversationId:string;generation:number;backendId:string;backendStarted:boolean;stopRequested:boolean}|null>(null);
  const draftIdRef=useRef<string|null>(null);
  const draftInitialRef=useRef<Conversation|null>(null);
  const materializingDraftRef=useRef<Promise<Conversation>|null>(null);
  const searchMatches=useConversationSearch(search,settings?.workspace_root,error=>setError(errorMessage(error)));
  const dragSensors=useSensors(useSensor(PointerSensor,{activationConstraint:{distance:6}}));
  const resetStreamMetrics=()=>{setStreamCharacters(0);streamStartedAt.current=null};
  const operationIsCurrent=(operation:NonNullable<typeof activeOperation.current>)=>activeOperation.current===operation&&operation.workspace===workspaceVersion.current&&operation.conversationId===activeIdRef.current;
  const beginOperation=(conversationId:string,backendId=conversationId)=>{const operation={workspace:workspaceVersion.current,conversationId,generation:++operationSequence.current,backendId,backendStarted:false,stopRequested:false};activeOperation.current=operation;setBusy(true);return operation};
  const invalidateOperation=()=>{const previous=activeOperation.current;activeOperation.current=null;setGeneratingId("");setCompacting(false);setStreamText("");setStreamReasoning("");resetStreamMetrics();if(previous?.backendStarted)void api.stop(previous.backendId).catch(()=>{});};
  const finishOperation=(operation:NonNullable<typeof activeOperation.current>)=>{if(activeOperation.current!==operation||operation.workspace!==workspaceVersion.current)return;activeOperation.current=null;setGeneratingId("");setCompacting(false);setStreamText("");setStreamReasoning("");setBusy(false)};
  useEffect(()=>{activeIdRef.current=activeId},[activeId]);

  useEffect(()=>{const media=window.matchMedia("(prefers-color-scheme: dark)");const update=()=>setSystemDark(media.matches);media.addEventListener("change",update);return()=>media.removeEventListener("change",update)},[]);
  useEffect(()=>localStorage.setItem(sidebarVisibleKey,String(sidebarOpen)),[sidebarOpen]);
  useEffect(()=>localStorage.setItem(sidebarWidthKey,String(sidebarWidth)),[sidebarWidth]);
  useEffect(()=>{if(settings?.workspace_root)writeWorkspaceState(settings.workspace_root,{activeId,folder:selectedFolder,archive:archiveView})},[settings?.workspace_root,activeId,selectedFolder,archiveView]);

  const refresh=useCallback(async(preferred?:string|null)=>{
    const workspace=workspaceVersion.current;const sequence=++listSequence.current;const selection=loadSequence.current;
    const [list,nextFolders]=await Promise.all([api.list(),api.folders()]);
    if(workspace!==workspaceVersion.current||sequence!==listSequence.current)return;
    setItems(list);setFolders(nextFolders);
    if(selection!==loadSequence.current)return;
    const requested=preferred===undefined?activeIdRef.current:preferred||"";
    if(requested===draftIdRef.current)return;
    const target=list.some(item=>item.id===requested)?requested:list.find(item=>!item.archived)?.id;
    const request=++loadSequence.current;
    if(target){try{const loaded=await api.load(target);if(workspace!==workspaceVersion.current||request!==loadSequence.current)return;activeIdRef.current=target;setConversation(withPreferredThinkingMode(loaded));setLockedTarget(null);setActiveId(target);localStorage.setItem("chatmark-active-conversation",target)}catch{if(workspace===workspaceVersion.current&&request===loadSequence.current){const meta=list.find(item=>item.id===target);setConversation(null);setLockedTarget(meta?.encrypted?{id:target,title:meta.title}:null);activeIdRef.current=target;setActiveId(target);localStorage.setItem("chatmark-active-conversation",target)}}}
    else{activeIdRef.current="";setConversation(null);setLockedTarget(null);setActiveId("");localStorage.removeItem("chatmark-active-conversation")}
  },[]);
  const refreshModels=useCallback(async(source:AppSettings|null=settings)=>{
    if(!source||refreshingModels.current||Date.now()-lastModelRefresh.current<5_000)return;
    refreshingModels.current=true;
    try{const catalogs=await api.refreshOllamaModels();if(settingsRef.current)setAvailableModels(mergeModelCatalogs(settingsRef.current,source,catalogs))}
    catch{/* A discovery failure leaves the saved selection intact. */}
    finally{lastModelRefresh.current=Date.now();refreshingModels.current=false}
  },[settings]);
  useEffect(()=>{
    let cancelled=false;const workspace=workspaceVersion.current;const request=++loadSequence.current;
    void(async()=>{
      const storedSettings=await api.settings();
      const saved=readWorkspaceState(storedSettings.workspace_root);
      activeIdRef.current=saved.activeId||localStorage.getItem("chatmark-active-conversation")||"";
      const [list,nextFolders]=await Promise.all([api.list(),api.folders()]);
      if(cancelled||workspace!==workspaceVersion.current)return;
      setSettings(storedSettings);setItems(list);setFolders(nextFolders);setActiveId(saved.activeId);setSelectedFolder(saved.folder);setArchiveView(saved.archive);
      void refreshModels(storedSettings);
      const target=list.find(item=>item.id===activeIdRef.current)||list.find(item=>!item.archived);
      if(!target||request!==loadSequence.current){if(!target){activeIdRef.current="";setActiveId("")}return}
      activeIdRef.current=target.id;setActiveId(target.id);localStorage.setItem("chatmark-active-conversation",target.id);
      if(target.encrypted)setLockedTarget({id:target.id,title:target.title});
      else{const loaded=await api.load(target.id);if(!cancelled&&workspace===workspaceVersion.current&&request===loadSequence.current)setConversation(withPreferredThinkingMode(loaded))}
    })().catch(async e=>{if(!cancelled&&workspace===workspaceVersion.current){setSettings(await api.settings().catch(()=>null));setError(errorMessage(e))}});
    return()=>{cancelled=true};
  },[]);
  const select=async(id:string,messageId?:string|null)=>{
    if(id!==activeIdRef.current)invalidateOperation();
    if(id!==conversation?.id){setUndoSnapshot(null);setEditingMessage(null);setCompactSelection([])}
    pendingMessageJump.current=messageId?{conversationId:id,messageId}:null;
    const workspace=workspaceVersion.current;const request=++loadSequence.current;
    const current=()=>workspace===workspaceVersion.current&&request===loadSequence.current;
    setBusy(true);
    try{
      if(conversation?.encrypted&&conversation.id!==id){await api.lock(conversation.id);setConversation(null)}
      if(!current())return;
      let loaded:Conversation;
      try{loaded=await api.load(id)}catch(error){if(!current())return;const meta=items.find(item=>item.id===id);if(!meta?.encrypted)throw error;draftIdRef.current=null;draftInitialRef.current=null;activeIdRef.current=id;setActiveId(id);setConversation(null);setComposer("");setPendingAttachments([]);setPendingImages([]);setLockedTarget({id,title:meta.title});localStorage.setItem("chatmark-active-conversation",id);return}
      if(!current())return;
      draftIdRef.current=null;draftInitialRef.current=null;
      activeIdRef.current=id;setConversation(withPreferredThinkingMode(loaded));setLockedTarget(null);setActiveId(id);setComposer("");setPendingAttachments([]);setPendingImages([]);localStorage.setItem("chatmark-active-conversation",id);
    }catch(e){if(current())setError(errorMessage(e))}finally{if(current())setBusy(false)}
  };
  const saveStored=async(next:Conversation):Promise<Conversation>=>{
    if(draftIdRef.current!==next.id)return api.save(next);
    if(materializingDraftRef.current){const stored=await materializingDraftRef.current;return api.save({...next,id:stored.id,created_at:stored.created_at})}
    const draftId=next.id;
    const operation=(async()=>{
      const created=await api.create({title:next.title,default_provider:next.default_provider,default_model:next.default_model,system_prompt:next.system_prompt,tags:next.tags,folder:next.folder});
      if(draftIdRef.current!==draftId)return created;
      const saved=await api.save({...next,id:created.id,created_at:created.created_at,updated_at:created.updated_at});
      if(draftIdRef.current===draftId){draftIdRef.current=null;draftInitialRef.current=null;if(activeIdRef.current===draftId){activeIdRef.current=saved.id;setActiveId(saved.id);setConversation(saved);localStorage.setItem("chatmark-active-conversation",saved.id)}}
      return saved;
    })();
    materializingDraftRef.current=operation;
    try{return await operation}finally{if(materializingDraftRef.current===operation)materializingDraftRef.current=null}
  };
  const toggleEncryption=async()=>{if(!conversation)return;if(conversation.encrypted){invalidateOperation();try{await api.lock(conversation.id);externalConsent.current.clear();setConversation(null);setUndoSnapshot(null);setEditingMessage(null);setComposer("");setPendingAttachments([]);setPendingImages([]);setCompactSelection([]);setLockedTarget({id:conversation.id,title:conversation.title})}catch(e){setError(errorMessage(e))}return}setEncryptDialogOpen(true)};
  const encryptConversation=async(password:string)=>{if(!conversation)throw new Error("No conversation selected.");const stored=await saveStored(conversation);const secured=await api.encrypt(stored.id,password);setConversation(secured);setLockedTarget(null);setEncryptDialogOpen(false);await refresh(secured.id)};
  const unlockConversation=async(password:string)=>{if(!unlockTarget)return;const target=unlockTarget;const loaded=await api.unlock(target.id,password);draftIdRef.current=null;draftInitialRef.current=null;activeIdRef.current=target.id;setActiveId(target.id);setConversation(withPreferredThinkingMode(loaded));setLockedTarget(null);localStorage.setItem("chatmark-active-conversation",target.id);setUnlockTarget(null)};
  const createAtFolder=useCallback(async(folder:string)=>{invalidateOperation();setBusy(false);const draft=withPreferredThinkingMode(createConversationDraft(settings,folder,selectedTag?[selectedTag]:[]));draftIdRef.current=draft.id;draftInitialRef.current=draft;activeIdRef.current=draft.id;loadSequence.current++;setConversation(draft);setLockedTarget(null);setActiveId(draft.id);setComposer("");setPendingAttachments([]);setPendingImages([]);setUndoSnapshot(null);setEditingMessage(null);setCompactSelection([]);setSelectedFolder(folder);setArchiveView(false);localStorage.removeItem("chatmark-active-conversation")},[settings,selectedTag]);
  const create=useCallback(async()=>createAtFolder(archiveView?"":selectedFolder),[createAtFolder,archiveView,selectedFolder]);
  const pinModel=async(providerId:string,model:string,pinned:boolean)=>{if(modelPinning)return;setModelPinning(true);try{setSettings(await api.setDefaultModel(providerId,model,pinned))}catch(e){setError(errorMessage(e))}finally{setModelPinning(false)}};
  const createFolder=async(name:string)=>{setFolderBusy(true);try{const folder=await api.createFolder(selectedFolder,name);setSelectedFolder(folder.path);setArchiveView(false);setFolderDialogOpen(false);await refresh()}catch(e){setError(errorMessage(e))}finally{setFolderBusy(false)}};
  const moveByDrop=async(id:string,folder:string)=>{const item=items.find(value=>value.id===id);if(!item||item.archived||item.folder===folder)return;setBusy(true);try{const moved=await api.moveToFolder(id,folder);if(conversation?.id===id)setConversation(moved);await refresh(id)}catch(e){setError(errorMessage(e))}finally{setBusy(false)}};
  const moveFolderByDrop=async(path:string,parent:string)=>{if(!folderMoveDestination(path,parent))return;setBusy(true);try{const moved=await api.moveFolder(path,parent);setSelectedFolder(current=>remapFolderPath(current,path,moved.path));await refresh(activeId)}catch(e){setError(errorMessage(e))}finally{setBusy(false)}};
  const startSidebarDrag=(event:DragStartEvent)=>setActiveDrag(event.active.data.current as SidebarDrag);
  const endSidebarDrag=(event:DragEndEvent)=>{const dragged=event.active.data.current as SidebarDrag|undefined;const folder=event.over?.data.current?.path;setActiveDrag(null);if(!dragged||typeof folder!=="string")return;if(dragged.kind==="folder")void moveFolderByDrop(dragged.path,folder);else void moveByDrop(dragged.id,folder)};
  const showConversationMenu=(event:React.MouseEvent,id:string)=>{event.preventDefault();event.stopPropagation();setSidebarMenu({kind:"conversation",path:id,x:event.clientX,y:event.clientY})};
  const showFolderMenu=(event:React.MouseEvent,path:string)=>{event.preventDefault();event.stopPropagation();setSelectedFolder(path);setSidebarMenu({kind:"folder",path,x:event.clientX,y:event.clientY})};
  const showRootMenu=(event:React.MouseEvent)=>{event.preventDefault();event.stopPropagation();setSelectedFolder("");setSidebarMenu({kind:"root",path:"",x:event.clientX,y:event.clientY})};
  const submitSidebarForm=async(value:string)=>{if(!sidebarForm)return;if(sidebarForm.operation==="rename-conversation"&&items.find(item=>item.id===sidebarForm.path)?.archived){setSidebarForm(null);return}setBusy(true);try{if(draftIdRef.current===sidebarForm.path&&conversation){if(!await persist({...conversation,...(sidebarForm.operation==="rename-conversation"?{title:value}:{folder:value})}))return}else if(sidebarForm.operation==="rename-conversation"){await api.renameConversation(sidebarForm.path,value);await refresh(sidebarForm.path)}else if(sidebarForm.operation==="move-conversation"){await moveByDrop(sidebarForm.path,value)}else{const renamed=await api.renameFolder(sidebarForm.path,value);setSelectedFolder(current=>remapFolderPath(current,sidebarForm.path,renamed.path));await refresh(activeId)}setSidebarForm(null)}catch(e){setError(errorMessage(e))}finally{setBusy(false)}};
  const togglePinnedFromMenu=async(id:string)=>{const item=items.find(value=>value.id===id);if(!item||item.archived)return;try{await api.pinConversation(id,!item.pinned);await refresh(activeId)}catch(e){setError(errorMessage(e))}finally{setSidebarMenu(null)}};
  const toggleCurrentPinned=async()=>{if(!conversation||conversation.archived)return;try{const stored=draftIdRef.current===conversation.id?await saveStored(conversation):conversation;const updated=await api.pinConversation(stored.id,!stored.pinned);setConversation(current=>current?.id===updated.id?{...current,pinned:updated.pinned}:current);await refresh(stored.id)}catch(e){setError(errorMessage(e))}};
  const openTagDialog=async(id?:string)=>{try{const target=id&&id!==conversation?.id?await api.load(id):conversation;if(!target||target.archived)return;setTagsDialogTarget(target);setDetailTags([...target.tags]);setTagsDialogOpen(true)}catch(e){setError(errorMessage(e))}};
  const archiveFromMenu=async(id:string)=>{const item=items.find(value=>value.id===id);if(!item)return;try{await api.archive(id,!item.archived);const wasActive=conversation?.id===id;if(wasActive){if(conversation.encrypted)await api.lock(id);setConversation(null);setActiveId("")}await refresh(wasActive?null:activeId)}catch(e){setError(errorMessage(e))}finally{setSidebarMenu(null)}};
  const confirmTrash=async()=>{if(!trashTarget)return;setBusy(true);try{if(trashTarget.kind==="conversation"){if(draftIdRef.current===trashTarget.path){draftIdRef.current=null;draftInitialRef.current=null}else await api.delete(trashTarget.path);if(conversation?.id===trashTarget.path){setConversation(null);setActiveId("")}}else{const removed=await api.deleteFolder(trashTarget.path);setSelectedFolder(current=>current===trashTarget.path||current.startsWith(`${trashTarget.path}/`)?"":current);if(conversation&&removed.includes(conversation.id)){setConversation(null);setActiveId("")}}setTrashTarget(null);await refresh()}catch(e){setError(errorMessage(e))}finally{setBusy(false)}};
const deleteTag=async(tag:string)=>{if(!window.confirm(`Delete tag “${tag}” from every conversation in this workspace? Conversation text will not be deleted.`))return;setBusy(true);try{const changed=await api.deleteTag(tag);const byId=new Map(changed.map(item=>[item.id,item]));setItems(current=>current.map(item=>byId.get(item.id)||item));setConversation(current=>{const meta=current&&byId.get(current.id);return current&&meta?{...current,tags:meta.tags,updated_at:meta.updated_at}:current});if(selectedTag&&tagKey(selectedTag)===tagKey(tag))setSelectedTag(null);setSearch("")}catch(e){setError(errorMessage(e))}finally{setBusy(false)}};
  const finishWorkspaceSwitch=async(next:AppSettings)=>{
    const [list,nextFolders]=await Promise.all([api.list(),api.folders()]);
    const saved=readWorkspaceState(next.workspace_root);
    const target=list.find(item=>item.id===saved.activeId)||list.find(item=>!item.archived);
    const loaded=target&&!target.encrypted?await api.load(target.id):null;
    invalidateOperation();workspaceVersion.current++;loadSequence.current++;listSequence.current++;
    activeIdRef.current=target?.id||"";
    draftIdRef.current=null;draftInitialRef.current=null;
    setSettings(next);setAvailableModels({});setItems(list);setFolders(nextFolders);setConversation(loaded?withPreferredThinkingMode(loaded):null);setComposer("");setPendingAttachments([]);setPendingImages([]);setLockedTarget(target?.encrypted?{id:target.id,title:target.title}:null);setActiveId(target?.id||"");setSelectedFolder(nextFolders.some(folder=>folder.path===saved.folder)?saved.folder:"");setSelectedTag(null);setArchiveView(saved.archive);setSearch("");setUndoSnapshot(null);setEditingMessage(null);setCompactSelection([]);externalConsent.current.clear();
    if(target)localStorage.setItem("chatmark-active-conversation",target.id);else localStorage.removeItem("chatmark-active-conversation");
    setWorkspaceDialogOpen(false);
  };
  const switchWorkspace=async(path:string)=>{if(!path||path===settings?.workspace_root)return;invalidateOperation();setBusy(true);workspaceVersion.current++;loadSequence.current++;listSequence.current++;let changed=false;try{const next=await api.switchWorkspace(path);changed=true;await finishWorkspaceSwitch(next)}catch(e){if(changed&&settings)await api.switchWorkspace(settings.workspace_root).catch(()=>{});setError(errorMessage(e))}finally{setBusy(false)}};
  const openWorkspace=async(path:string)=>{const chosen=path||await api.chooseWorkspace(settings?.workspace_root);if(chosen)await switchWorkspace(chosen)};
  const createWorkspace=async(parent:string,name:string)=>{invalidateOperation();setBusy(true);workspaceVersion.current++;loadSequence.current++;listSequence.current++;let changed=false;try{const next=await api.createWorkspace(parent,name);changed=true;await finishWorkspaceSwitch(next)}catch(e){if(changed&&settings)await api.switchWorkspace(settings.workspace_root).catch(()=>{});setError(errorMessage(e))}finally{setBusy(false)}};
  const forgetWorkspace=async(path:string)=>{try{setSettings(await api.forgetWorkspace(path))}catch(e){setError(errorMessage(e))}};
  const showWorkspace=async(path:string)=>{try{await api.showWorkspace(path)}catch(e){setError(errorMessage(e))}};
  const persist=async(next:Conversation)=>{if(draftIdRef.current===next.id&&draftInitialRef.current&&!draftHasChanges(draftInitialRef.current,next)){setConversation(next);return true}setBusy(true);try{const saved=await saveStored(next);if(activeIdRef.current===saved.id)setConversation(saved);await refresh(activeIdRef.current===saved.id?saved.id:activeIdRef.current);return true}catch(e){setError(errorMessage(e));return false}finally{setBusy(false)}};
  const allowExternal=(target:Conversation,providerId=target.default_provider)=>{const destination=settings?.providers.find(item=>item.id===providerId);if(!target.encrypted||!destination||destination.local)return true;const key=JSON.stringify([settings?.workspace_root,target.id,destination.id]);if(externalConsent.current.has(key))return true;const allowed=window.confirm(`This encrypted conversation will be decrypted in memory and its active context sent to ${destination.name}. Continue?`);if(allowed)externalConsent.current.add(key);return allowed};
  const reloadPartial=async(operation:NonNullable<typeof activeOperation.current>)=>{if(!operation.backendStarted||!operationIsCurrent(operation))return;try{const saved=await api.load(operation.conversationId);if(!operationIsCurrent(operation))return;setConversation(saved);await refresh(saved.id)}catch{/* Keep the visible conversation if the checkpoint cannot be loaded. */}};
  const send=async(generate=true)=>{
    if(!conversation||(!composer.trim()&&!pendingImages.length&&!pendingAttachments.length)||busy||(generate&&conversation.default_provider&&conversation.default_model&&!allowExternal(conversation)))return;
    const source=conversation;const text=composer.trim();const attachments=pendingAttachments;const images=pendingImages;let appended=false;
    const operation=beginOperation(source.id);
    setComposer("");setPendingAttachments([]);setPendingImages([]);
    try{
      const configured=await saveStored(source);
      if(configured.id!==operation.conversationId&&activeOperation.current===operation){operation.conversationId=configured.id;operation.backendId=configured.id}
      if(!operationIsCurrent(operation))return;
      const imageAttachments=await Promise.all(images.map(image=>api.attachImage(configured.id,image.data,image.mimeType)));
      if(!operationIsCurrent(operation))return;
      let updated=await api.append(configured.id,{role:"user",content:text,attachments:[...attachments,...imageAttachments]});appended=true;
      if(!operationIsCurrent(operation))return;
      if(updated.title==="New conversation"){updated.title=(text.replace(/\s+/g," ").slice(0,64)||((images.length||attachments.some(item=>item.kind==="image"))?"Image":"Attachment"));updated=await api.save(updated)}
      if(!operationIsCurrent(operation))return;
      setConversation(updated);
      if(generate&&updated.default_provider&&updated.default_model&&!operation.stopRequested){setGeneratingId(updated.id);setStreamText("");setStreamReasoning("");resetStreamMetrics();operation.backendStarted=true;updated=await api.generate(updated.id);if(!operationIsCurrent(operation))return;setConversation(updated)}
      if(operationIsCurrent(operation))await refresh(updated.id);
    }catch(e){if(operationIsCurrent(operation)){if(!appended){setComposer(text);setPendingAttachments(attachments);setPendingImages(images)}await reloadPartial(operation);if(operationIsCurrent(operation)&&!operation.stopRequested)setError(errorMessage(e))}}
    finally{finishOperation(operation)}
  };
  const pasteImage=(event:React.ClipboardEvent<HTMLTextAreaElement>)=>{const files=Array.from(event.clipboardData.items).filter(item=>item.kind==="file"&&item.type.startsWith("image/")).map(item=>item.getAsFile()).filter((file):file is File=>!!file);if(!files.length)return;event.preventDefault();const targetId=conversation?.id;const text=event.clipboardData.getData("text/plain");if(text)setComposer(current=>current+text);void Promise.all(files.map(readImage)).then(images=>{if(activeIdRef.current===targetId)setPendingImages(current=>[...current,...images])}).catch(error=>setError(errorMessage(error)))};
  const attach=async()=>{if(!conversation)return;try{const source=await api.chooseAttachment();if(source){const wasDraft=draftIdRef.current===conversation.id;const stored=wasDraft?await saveStored(conversation):conversation;const attachment=await api.attach(stored.id,source,true);setPendingAttachments(items=>[...items,attachment]);if(wasDraft)await refresh(stored.id)}}catch(e){setError(errorMessage(e))}};
  const addReference=async(type:ReferenceKind,value:string)=>{if(!conversation)throw new Error("No conversation selected.");if(type==="file-link"){const attachment=await api.attach(conversation.id,value,false);setPendingAttachments(items=>[...items,attachment]);return}setPendingAttachments(items=>[...items,{id:crypto.randomUUID(),name:type==="text"?value.replace(/\s+/g," ").slice(0,40)||"Pasted text":value,kind:type,path:value,copied:false}])};
  const stop=async()=>{const operation=activeOperation.current;if(operation){operation.stopRequested=true;if(operation.backendStarted)await api.stop(operation.backendId)}};
  const selectedCompactChoice=compactModelChoice?.conversationId===conversation?.id&&compactModelChoice?.workspace===workspaceVersion.current?compactModelChoice:null;
  const compactProviderId=selectedCompactChoice?.providerId??conversation?.default_provider??settings?.default_provider??null;
  const compactProvider=settings?.providers.find(item=>item.id===compactProviderId);
  const compactModel=selectedCompactChoice?.model??(compactProviderId===conversation?.default_provider?conversation?.default_model:null)??compactProvider?.default_model??(compactProviderId===settings?.default_provider?settings.default_model:null);
  const compactSelectedMessages=conversation?conversation.messages.filter(message=>compactSelection.includes(message.id)):[];
  const compactEstimatedTokens=Math.ceil(compactSelectedMessages.reduce((total,message)=>total+message.content.length,0)/4);
  const selectForCompact=(id:string)=>{if(compacting)return;if(compactSelection.length!==1)setCompactModelChoice(null);const active=conversation?visibleMessages(conversation):[];setCompactSelection(current=>{if(current.length!==1)return[id];const from=active.findIndex(message=>message.id===current[0]);const to=active.findIndex(message=>message.id===id);if(from<0||to<0)return[id];const [start,end]=from<to?[from,to]:[to,from];return active.slice(start,end+1).map(message=>message.id)})};
  const compact=async()=>{if(!conversation||busy||compactSelection.length<2||!compactProviderId||!compactModel||!compactThinkingReady||!allowExternal(conversation,compactProviderId))return;const operation=beginOperation(conversation.id,`compact:${conversation.id}`);setStreamText("");setStreamReasoning("");resetStreamMetrics();setCompacting(true);try{await api.save(conversation);if(!operationIsCurrent(operation)||operation.stopRequested)return;operation.backendStarted=true;const updated=await api.compact(conversation.id,compactSelection,compactProviderId,compactModel);if(!operationIsCurrent(operation))return;setConversation(updated);setCompactSelection([]);setCompactModelChoice(null);await refresh(updated.id)}catch(e){if(operationIsCurrent(operation)&&!operation.stopRequested)setError(errorMessage(e))}finally{finishOperation(operation)}};
  const createBranch=async(messageId:string,encrypted:boolean,password:string|null)=>{if(!conversation)throw new Error("No conversation selected.");const source=conversation;const fork=await api.fork(source.id,messageId,password,encrypted);setPendingBranch(null);try{if(source.encrypted)await api.lock(source.id);await refresh(fork.id)}catch(e){setError(errorMessage(e))}};
  const forkAt=(messageId:string)=>{if(!conversation)return;if(conversation.encrypted){setPendingBranch(messageId);return}void createBranch(messageId,false,null).catch(e=>setError(errorMessage(e)))};
  const generateFor=async(target:Conversation)=>{if(!allowExternal(target))return;const operation=beginOperation(target.id);setGeneratingId(target.id);setStreamText("");setStreamReasoning("");resetStreamMetrics();try{const configured=await saveStored(target);if(configured.id!==operation.conversationId&&activeOperation.current===operation){operation.conversationId=configured.id;operation.backendId=configured.id;setGeneratingId(configured.id)}if(!operationIsCurrent(operation)||operation.stopRequested)return;operation.backendStarted=true;const updated=await api.generate(configured.id);if(!operationIsCurrent(operation))return;setConversation(updated);await refresh(updated.id)}catch(e){if(operationIsCurrent(operation)){await reloadPartial(operation);if(operationIsCurrent(operation)&&!operation.stopRequested)setError(errorMessage(e))}}finally{finishOperation(operation)}};
  const continueResponse=async(message:Message)=>{if(!conversation||busy||!allowExternal(conversation))return;const source=conversation;const operation=beginOperation(source.id);setGeneratingId(source.id);setStreamText("");setStreamReasoning("");resetStreamMetrics();try{const configured=await api.save(source);if(!operationIsCurrent(operation)||operation.stopRequested)return;operation.backendStarted=true;const updated=await api.continueReply(configured.id,message.id);if(!operationIsCurrent(operation))return;setConversation(updated);await refresh(updated.id)}catch(e){if(operationIsCurrent(operation)){await reloadPartial(operation);if(operationIsCurrent(operation)&&!operation.stopRequested)setError(errorMessage(e))}}finally{finishOperation(operation)}};
  const activateSendAction=()=>{if(!conversation||busy||generatingId)return;if(sendAction==="send-only"){void send(false);return}if(!thinkingCanGenerate)return;if(sendAction==="send"){void send();return}if(!conversation.default_provider||!conversation.default_model)return;const latest=[...visibleMessages(conversation)].reverse().find(message=>message.role==="user"||message.role==="assistant");if(!latest)return;if(latest.role==="user")void generateFor(conversation);else void continueResponse(latest)};
  const regenerate=async(message:Message)=>{if(!conversation||busy||!allowExternal(conversation))return;const source=conversation;const workspace=workspaceVersion.current;const selection=loadSequence.current;const next={...source,messages:source.messages.map(item=>item.id===message.id?{...item,state:"excluded" as const}:item)};try{const saved=await api.save(next);if(workspace!==workspaceVersion.current||selection!==loadSequence.current||activeIdRef.current!==source.id)return;setConversation(saved);await generateFor(saved)}catch(e){if(workspace===workspaceVersion.current&&selection===loadSequence.current)setError(errorMessage(e))}};
  const editMessage=(message:Message)=>setEditingMessage({id:message.id,content:message.content,role:message.role});
  const saveEditedMessage=async()=>{if(!conversation||!editingMessage)return;const snapshot=structuredClone(conversation);const next=withEditedMessage(conversation,editingMessage.id,editingMessage.content,new Date().toISOString());if(!next){setError("The message no longer exists in this conversation.");setEditingMessage(null);return}if(await persist(next)){setUndoSnapshot(snapshot);setEditingMessage(null)}};
  const deleteMessage=(message:Message)=>{if(!conversation)return;setUndoSnapshot(structuredClone(conversation));const index=conversation.messages.findIndex(item=>item.id===message.id);void persist({...conversation,messages:conversation.messages.map((item,i)=>i===index?{...item,state:"deleted" as const}:i>index?{...item,inconsistent:true}:item)})};
  const undoLastChange=async()=>{if(!undoSnapshot||undoSnapshot.id!==conversation?.id)return;const snapshot=undoSnapshot;setUndoSnapshot(null);if(!await persist(snapshot))setUndoSnapshot(snapshot)};
  const changePassword=async()=>{if(!conversation)return;const password=window.prompt("New conversation password");if(!password)return;const confirmation=window.prompt("Confirm the new password");if(password!==confirmation){setError("Passwords do not match.");return}try{await api.changePassword(conversation.id,password)}catch(e){setError(errorMessage(e))}};
  const removeEncryption=async()=>{if(!conversation||!window.confirm("Remove encryption from this conversation and its Markdown body?"))return;try{const updated=await api.removeEncryption(conversation.id);setConversation(updated);await refresh(updated.id)}catch(e){setError(errorMessage(e))}};
  const restoreHidden=()=>{if(!conversation)return;void persist({...conversation,messages:conversation.messages.map(message=>message.state==="deleted"||message.state==="excluded"?{...message,state:"active" as const}:message)})};
  const toggleContextMessage=(id:string)=>{if(!conversation)return;const excluded=new Set(conversation.context.excluded_message_ids);excluded.has(id)?excluded.delete(id):excluded.add(id);void persist({...conversation,context:{...conversation.context,excluded_message_ids:[...excluded]}})};
  const importChat=async()=>{try{const source=await api.chooseConversationFile();if(!source)return;const imported=await api.importConversation(source);await refresh(imported.id)}catch(e){setError(errorMessage(e))}};
  const exportChat=async()=>{if(!conversation){setError("Select a conversation to export.");return}if(conversation.archived){setError("Restore the conversation before exporting.");return}try{const directory=await api.chooseExportFolder();if(!directory)return;let decrypted=false;if(conversation.encrypted){decrypted=window.confirm("Export a decrypted Markdown copy? Cancel exports the encrypted file unchanged.")}const stored=draftIdRef.current===conversation.id?await saveStored(conversation):conversation;const destination=await api.exportConversation(stored.id,directory,decrypted);if(stored.id!==conversation.id)await refresh(stored.id);setError(`Exported to ${destination}`)}catch(e){setError(errorMessage(e))}};
  const archive=useCallback(async()=>{if(!conversation&&!lockedTarget){setError("Select a conversation to archive or restore.");return}if(conversation&&draftIdRef.current===conversation.id&&!conversation.messages.length){setError("Send a message before archiving this conversation.");return}try{const meta=lockedTarget?items.find(item=>item.id===lockedTarget.id):null;const stored=conversation?(draftIdRef.current===conversation.id?await saveStored(conversation):conversation):null;const id=stored?.id||lockedTarget!.id;await api.archive(id,!(stored?.archived??meta?.archived??false));if(stored?.encrypted)await api.lock(id);setConversation(null);setLockedTarget(null);setActiveId("");await refresh(null)}catch(e){setError(errorMessage(e))}},[conversation,lockedTarget,items,refresh]);
  const menu=useCallback((action:MenuAction)=>{if(action==="chatmark.new-conversation")void create();if(action==="chatmark.new-folder")setFolderDialogOpen(true);if(action==="chatmark.import")void importChat();if(action==="chatmark.export")void exportChat();if(action==="chatmark.settings")setSettingsOpen(true);if(action==="chatmark.search")searchRef.current?.focus();if(action==="chatmark.archive")void archive();if(action==="chatmark.toggle-sidebar")setSidebarOpen(value=>!value);if(action==="chatmark.toggle-context"&&conversation)setContextOpen(value=>!value);if(action==="chatmark.theme.day")setColorModeOverride("light");if(action==="chatmark.theme.night")setColorModeOverride("dark");if(action==="chatmark.theme.settings")setColorModeOverride(null);if(action==="chatmark.quit")void api.exit()},[create,archive,conversation,importChat,exportChat]);
  const menuHandlerRef=useRef(menu);menuHandlerRef.current=menu;
  useEffect(()=>{const unlisten=events.menu(action=>menuHandlerRef.current(action));return()=>{void unlisten.then(fn=>fn())}},[]);
  useEffect(()=>{const close=events.closeRequested(async()=>{invalidateOperation();await api.lockAll();setConversation(null);setUndoSnapshot(null);setEditingMessage(null);await api.hide()});const exit=events.exitRequested(async()=>{invalidateOperation();await api.lockAll();await api.exit()});return()=>{void close.then(fn=>fn());void exit.then(fn=>fn())}},[]);
  useEffect(()=>{const lockOnSleep=()=>{if(document.visibilityState==="hidden"&&conversation?.encrypted){invalidateOperation();void api.lockAll().finally(()=>{externalConsent.current.clear();setConversation(null);setUndoSnapshot(null);setEditingMessage(null);setComposer("");setPendingAttachments([]);setPendingImages([]);setActiveId("")})}};document.addEventListener("visibilitychange",lockOnSleep);return()=>document.removeEventListener("visibilitychange",lockOnSleep)},[conversation]);
  useEffect(()=>{const unlisten=events.generationChunk(event=>{const operation=activeOperation.current;if(!operation||operation.backendId!==event.conversation_id||operation.workspace!==workspaceVersion.current||operation.conversationId!==activeIdRef.current)return;if(streamStartedAt.current===null)streamStartedAt.current=performance.now();setStreamCharacters(value=>value+[...event.delta].length);if(event.kind==="reasoning")setStreamReasoning(value=>value+event.delta);else setStreamText(value=>value+event.delta)});return()=>{void unlisten.then(fn=>fn())}},[]);
  useLayoutEffect(()=>{const messages=messagesRef.current;if(!messages||!conversation)return;const jump=pendingMessageJump.current;if(jump?.conversationId===conversation.id){pendingMessageJump.current=null;const target=Array.from(messages.querySelectorAll<HTMLElement>("[data-message-id]")).find(element=>element.dataset.messageId===jump.messageId);if(target){messages.scrollTop+=target.getBoundingClientRect().top-messages.getBoundingClientRect().top-16;return}}messages.scrollTop=messages.scrollHeight},[conversation?.id]);
  useEffect(()=>{const container=messagesRef.current;if(!container)return;if(generatingId){container.scrollTop=container.scrollHeight;return}if(!compacting)return;const preview=container.querySelector<HTMLElement>('[data-message-id="compact-stream"]');if(!preview)return;const viewport=container.getBoundingClientRect(),card=preview.getBoundingClientRect();if(card.bottom>viewport.bottom)container.scrollTop+=card.bottom-viewport.bottom+16;else if(card.top<viewport.top)container.scrollTop+=card.top-viewport.top-16},[streamText,streamReasoning,generatingId,compacting]);

  const allTags=useMemo(()=>tagCatalog(items),[items]);
  const parents=useMemo(()=>new Map(items.map(item=>[item.id,item])),[items]);
  const openParent=(parent:ConversationMeta,messageId:string|null)=>{setSearch("");setSelectedTag(null);setArchiveView(parent.archived);setSelectedFolder(parent.folder);void select(parent.id,messageId)};
  const filtered=useMemo(()=>[...(searchMatches||items).filter(item=>item.archived===archiveView&&(!selectedTag||item.tags.some(tag=>tagKey(tag)===tagKey(selectedTag))))].sort((a,b)=>(archiveView?0:Number(b.pinned)-Number(a.pinned))||(sortMode==="title"?a.title.localeCompare(b.title):sortMode==="created"?b.created_at.localeCompare(a.created_at):b.updated_at.localeCompare(a.updated_at))),[items,searchMatches,archiveView,sortMode,selectedTag]);
  const pinnedItems=useMemo(()=>archiveView?[]:filtered.filter(item=>item.pinned),[filtered,archiveView]);
  const regularItems=useMemo(()=>archiveView?filtered:filtered.filter(item=>!item.pinned),[filtered,archiveView]);
  const tree=useMemo(()=>archiveView?regularItems.map(item=>({...item,children:[]})):buildConversationTree(regularItems.filter(item=>!item.folder),sortMode),[regularItems,archiveView,sortMode]);
  const folderTree=useMemo(()=>{
    if(!selectedTag)return buildFolderTree(folders);
    const matchingPaths=new Set<string>();
    for(const item of regularItems){
      if(!item.folder)continue;
      const parts=item.folder.split("/");
      for(let depth=1;depth<=parts.length;depth++)matchingPaths.add(parts.slice(0,depth).join("/"));
    }
    return buildFolderTree(folders.filter(folder=>matchingPaths.has(folder.path)));
  },[folders,regularItems,selectedTag]);
  const messages=conversation?visibleMessages(conversation):[];
  const unlockedId=conversation?.encrypted?conversation.id:null;
  const lastConversationalMessage=[...messages].reverse().find(message=>message.role==="user"||message.role==="assistant");
  const canContinue=!!conversation?.default_provider&&!!conversation?.default_model&&!!lastConversationalMessage;
  const provider=settings?.providers.find(item=>item.id===conversation?.default_provider);
  const thinkingKey=provider&&conversation?.default_model?JSON.stringify([provider.id,provider.kind,provider.base_url,provider.headers,provider.has_api_key,conversation.default_model,settings?.workspace_root,settingsRevision]):null;
  useEffect(()=>{
    let cancelled=false;
    setThinkingOptions(null);
    if(!thinkingKey||!provider?.id||!conversation?.default_model)return;
    const providerId=provider.id, model=conversation.default_model;
    const apply=(value:ThinkingOptions)=>{
      if(cancelled)return;
      setThinkingOptions({key:thinkingKey,value});
      if(value.status!=="unavailable"){
        const preferred=preferredThinkingMode(providerId,model);
        if(preferred&&!value.modes.includes(preferred))rememberThinkingMode(providerId,model,"auto");
      }
      if(value.status!=="unavailable")setConversation(current=>current?.default_provider===providerId&&current.default_model===model&&!value.modes.includes(current.thinking_mode)?{...current,thinking_mode:"auto"}:current);
    };
    void api.modelThinkingOptions(providerId,model).then(apply).catch(()=>apply({modes:["auto"],status:"unavailable"}));
    return()=>{cancelled=true};
  },[thinkingKey]);
  const currentThinkingOptions=thinkingOptions?.key===thinkingKey?thinkingOptions:null;
  const thinkingModes=currentThinkingOptions?.value.modes||["auto"];
  const thinkingReady=!thinkingKey||!!currentThinkingOptions;
  const thinkingCanGenerate=thinkingReady&&(!currentThinkingOptions||!conversation||thinkingModes.includes(conversation.thinking_mode));
  const compactThinkingReady=compactProviderId!==conversation?.default_provider||compactModel!==conversation?.default_model||thinkingCanGenerate;
  const visibleSettings=settingsPreview||settings;
  const configuredMode=resolvedMode(visibleSettings?.color_mode||"system",systemDark);
  const colorMode=settingsPreview?configuredMode:colorModeOverride||configuredMode;
  const appStyle=visibleSettings?appearanceVariables({...visibleSettings,color_mode:colorMode},systemDark):undefined;
  const shellStyle={...appStyle,"--sidebar-width":`${sidebarWidth}px`} as React.CSSProperties;
  const clampSidebarWidth=(width:number)=>Math.min(Math.max(width,240),Math.min(640,Math.max(240,window.innerWidth-360)));
  const liveTokensPerSecond=streamStartedAt.current!==null&&streamCharacters>0?Math.ceil(streamCharacters/4)/Math.max((performance.now()-streamStartedAt.current)/1000,.001):null;
  const streamingMessage:Message={id:compacting?"compact-stream":"stream",role:compacting?"summary":"assistant",content:streamText||(!streamReasoning?"…":""),reasoning:streamReasoning,created_at:new Date().toISOString(),attachments:[],state:"active",interrupted:false,source_message_ids:[],provider:compacting?compactProviderId:null,model:compacting?compactModel:null,tokens_per_second:liveTokensPerSecond,output_tokens:Math.ceil(streamCharacters/4)};
  const menuConversation=sidebarMenu?.kind==="conversation"?items.find(item=>item.id===sidebarMenu.path):undefined;
  const menuFolder=sidebarMenu?.kind==="folder"?folders.find(folder=>folder.path===sidebarMenu.path):undefined;

  return <main className={`shell ${sidebarOpen?"":"sidebar-collapsed"}`} style={shellStyle} onClick={()=>sidebarMenu&&setSidebarMenu(null)}>
    {sidebarOpen&&<aside className="sidebar"><header className="brand"><div><strong>Chatmark</strong><span>Local conversations</span></div><nav className="brand-actions" aria-label="Create and settings"><button className="sidebar-icon-button" title={selectedFolder?`New folder inside ${selectedFolder}`:"New folder"} aria-label="New folder" onClick={()=>setFolderDialogOpen(true)}><FolderPlus/></button><button className="sidebar-icon-button" title="New conversation" aria-label="New conversation" onClick={create}><MessageSquarePlus/></button><button className="sidebar-icon-button" title="Settings" aria-label="Settings" onClick={()=>setSettingsOpen(true)}><Settings/></button></nav></header>
      <label className="search"><Search/><input ref={searchRef} value={search} onChange={e=>{setSearch(e.target.value);if(e.target.value.trim().toLowerCase().startsWith("tag:"))setSelectedTag(null)}} placeholder="Search or tag:name"/><kbd>⌘K</kbd></label>
      <nav className="sidebar-tabs"><button className={!archiveView?"active":""} onClick={()=>setArchiveView(false)}>Conversations</button><button className={archiveView?"active":""} onClick={()=>setArchiveView(true)}>Archive</button><select title="Sort conversations" value={sortMode} onChange={e=>setSortMode(e.target.value as typeof sortMode)}><option value="updated">Updated</option><option value="created">Created</option><option value="title">Title</option></select></nav>
<DndContext sensors={dragSensors} collisionDetection={pointerWithin} onDragStart={startSidebarDrag} onDragCancel={()=>setActiveDrag(null)} onDragEnd={endSidebarDrag}><div className="conversation-tree">{!!pinnedItems.length&&<PinnedSection items={pinnedItems} active={activeId} unlockedId={unlockedId} select={select} menu={showConversationMenu} parents={parents} openParent={openParent}/>} {!archiveView&&<ChatsRoot selected={selectedFolder===""} select={()=>setSelectedFolder("")} menu={showRootMenu}/>} {!archiveView&&folderTree.map(folder=><FolderTreeItem key={folder.path} node={folder} items={regularItems} sortMode={sortMode} active={activeId} unlockedId={unlockedId} activeDrag={activeDrag} selected={selectedFolder} select={select} selectFolder={setSelectedFolder} menuConversation={showConversationMenu} menuFolder={showFolderMenu} parents={parents} openParent={openParent}/>)}{tree.map(node=><TreeItem key={node.id} node={node} active={activeId} unlockedId={unlockedId} select={select} menu={showConversationMenu} parents={parents} openParent={openParent} draggable={!archiveView}/>)}{!tree.length&&!pinnedItems.length&&(archiveView||!folderTree.length)&&<p className="empty-list">{search||selectedTag?"Nothing found":archiveView?"Archive is empty":"Create your first conversation"}</p>}</div><DragOverlay dropAnimation={null}>{activeDrag&&<div className="conversation-drag-overlay">{activeDrag.kind==="folder"?<Folder/>:<MessageSquarePlus/>}<span>{activeDrag.title}</span></div>}</DragOverlay></DndContext>
      <div className="tag-section"><div className="tag-section-header"><Tag/><span>Tags</span><button onClick={()=>setTagsOpen(true)}>Manage</button></div><div className="tag-section-list">{allTags.map(item=><button className={`tag-filter ${selectedTag&&tagKey(selectedTag)===tagKey(item.name)?"active":""}`} key={tagKey(item.name)} onClick={()=>setSelectedTag(current=>current&&tagKey(current)===tagKey(item.name)?null:item.name)} title={`Filter by ${item.name}`}><span>{item.name}</span><small>{item.count}</small></button>)}{!allTags.length&&<p className="tag-section-empty">No tags yet</p>}</div></div>
      <footer className="workspace"><Square/><select aria-label="Workspace" title={settings?.workspace_root} value={settings?.workspace_root||""} onChange={event=>void switchWorkspace(event.target.value)}>{settings?.workspace_roots.map(path=><option key={path} value={path}>{path.split("/").pop()||path}{settings.workspace_roots.filter(other=>other.split("/").pop()===path.split("/").pop()).length>1?` — ${path}`:""}</option>)}</select><button className="icon" title="Manage workspaces" onClick={()=>setWorkspaceDialogOpen(true)}><FolderPlus/></button><button className="icon" title="Import conversation" onClick={importChat}><Download/></button></footer>
    </aside>}
    {sidebarOpen&&<div className="sidebar-resizer" role="separator" aria-label="Resize sidebar" aria-orientation="vertical" tabIndex={0} onPointerDown={event=>event.currentTarget.setPointerCapture(event.pointerId)} onPointerMove={event=>{if(event.currentTarget.hasPointerCapture(event.pointerId))setSidebarWidth(clampSidebarWidth(event.clientX))}} onPointerUp={event=>{if(event.currentTarget.hasPointerCapture(event.pointerId))event.currentTarget.releasePointerCapture(event.pointerId)}} onKeyDown={event=>{if(event.key==="ArrowLeft")setSidebarWidth(width=>clampSidebarWidth(width-20));if(event.key==="ArrowRight")setSidebarWidth(width=>clampSidebarWidth(width+20))}}/>}
    <section className="content"><header className="topbar"><button className="icon header-icon-button sidebar-toggle" title={sidebarOpen?"Hide sidebar":"Show sidebar"} aria-label={sidebarOpen?"Hide sidebar":"Show sidebar"} aria-expanded={sidebarOpen} onClick={()=>setSidebarOpen(value=>!value)}>{sidebarOpen?<PanelLeftClose size={18}/>:<PanelLeftOpen size={18}/>}</button>{conversation?<>
      {conversation.archived?<strong className="title-input" title={conversation.title}>{conversation.title}</strong>:<input className="title-input" value={conversation.title} onChange={e=>setConversation({...conversation,title:e.target.value})} onBlur={()=>void persist(conversation)}/>}
      {conversation.archived?<div className="top-actions"><button className="icon" title="Restore conversation" aria-label="Restore conversation" onClick={archive}><ArchiveRestore/></button><button className="icon" title="Move to Trash" aria-label="Move to Trash" onClick={()=>setTrashTarget({kind:"conversation",path:conversation.id,name:conversation.title})}><Trash2/></button></div>:<div className="top-actions"><button className="icon" title={conversation.encrypted?"Lock now":"Encrypt conversation"} onClick={toggleEncryption}>{conversation.encrypted?<UnlockKeyhole/>:<LockKeyhole/>}</button><button className="icon" title="Archive" onClick={archive}><Archive/></button><ConversationToolbox pinned={conversation.pinned} encrypted={conversation.encrypted} hasHidden={conversation.messages.some(message=>message.state==="deleted"||message.state==="excluded")} createdAt={conversation.created_at} updatedAt={conversation.updated_at} onRename={()=>setSidebarForm({operation:"rename-conversation",path:conversation.id,value:conversation.title})} onMove={()=>setSidebarForm({operation:"move-conversation",path:conversation.id,value:conversation.folder})} onTags={()=>void openTagDialog()} onExport={()=>void exportChat()} onPin={()=>void toggleCurrentPinned()} onRestoreHidden={restoreHidden} onChangePassword={()=>void changePassword()} onRemoveEncryption={()=>void removeEncryption()} onTrash={()=>setTrashTarget({kind:"conversation",path:conversation.id,name:conversation.title})}/><button onClick={()=>setContextOpen(value=>!value)}><FileText/>Context <span>{estimatedTokens(conversation).toLocaleString()} est.</span></button></div>}
    </>:<strong>{lockedTarget?.title||"Chatmark"}</strong>}<button className="icon header-icon-button theme-toggle" type="button" title={colorMode==="dark"?"Day mode":"Night mode"} aria-label={colorMode==="dark"?"Switch to day mode":"Switch to night mode"} onClick={()=>setColorModeOverride(colorMode==="dark"?"light":"dark")}>{colorMode==="dark"?<Sun size={17}/>:<Moon size={17}/>}</button></header>
    {conversation?<div className="conversation-layout"><div className="conversation-pane">
<div className="conversation-meta">{conversation.parent_conversation_id&&<button title={`Forked at message ${conversation.forked_from_message_id||"unknown"}`} onClick={()=>{const parent=parents.get(conversation.parent_conversation_id!);if(parent)openParent(parent,conversation.forked_from_message_id??null);else setError("Parent conversation is unavailable.")}}><GitBranch/>Parent conversation</button>}<button onClick={()=>setSystemOpen(value=>!value)}><ChevronRight className={systemOpen?"rotated":""}/>System prompt</button>{systemOpen&&<textarea value={conversation.system_prompt} placeholder="Instructions applied to this conversation" readOnly={conversation.archived} onChange={e=>setConversation({...conversation,system_prompt:e.target.value})} onBlur={()=>!conversation.archived&&void persist(conversation)}/>}</div>
      <div className="messages" ref={messagesRef}>{messages.length?messages.map(message=>{
        if(compacting&&compactSelection.includes(message.id))return compactSelection[0]===message.id
          ?<MessageCard key="compact-stream" streaming message={streamingMessage} onEdit={()=>{}} onDelete={()=>{}} onFork={()=>{}}/>
          :null;
        return <MessageCard key={message.id} message={message} conversationId={conversation.id} readOnly={conversation.archived} selected={compactSelection.includes(message.id)} editing={!conversation.archived&&editingMessage?.id===message.id?editingMessage.content:undefined} editingBusy={busy} onEditingChange={content=>setEditingMessage(current=>current?.id===message.id?{...current,content}:current)} onEditingSave={()=>void saveEditedMessage()} onEditingCancel={()=>setEditingMessage(null)} onSelect={message.role!=="summary"?()=>selectForCompact(message.id):undefined} onRestore={message.role==="summary"?async()=>{try{const updated=await api.restoreCompact(conversation.id,message.id);setConversation(updated);await refresh(updated.id)}catch(e){setError(errorMessage(e))}}:undefined} onContinue={message.role==="assistant"&&message.interrupted?()=>void continueResponse(message):undefined} onRegenerate={message.role==="assistant"?()=>void regenerate(message):undefined} onEdit={()=>editMessage(message)} onDelete={()=>deleteMessage(message)} onFork={()=>void forkAt(message.id)}/>;
      }):!generatingId&&<div className="welcome"><div className="welcome-icon"><Sparkles/></div><h1>Start a lasting conversation</h1><p>Messages are stored as readable Markdown on your computer. You can edit, branch, compact, and archive them at any time.</p></div>}{generatingId&&<MessageCard streaming message={streamingMessage} onEdit={()=>{}} onDelete={()=>{}} onFork={()=>{}}/>}</div>
      {!conversation.archived&&<div className={`composer-wrap ${compactSelection.length?"composer-wrap-compact":""}`}><div className="composer">
        {compactSelection.length?<div className="composer-compact-summary" aria-live="polite"><strong>Compact</strong><span>{compactSelection.length===1?"Choose the other end of the range":`${compactSelection.length} messages · ~${compactEstimatedTokens.toLocaleString()} tokens`}</span></div>:<>
        {(!!pendingAttachments.length||!!pendingImages.length)&&<div className="pending-attachments">{pendingAttachments.map(item=><span className="chip" key={item.id}>{item.kind}: {item.name}<button onClick={()=>setPendingAttachments(items=>items.filter(value=>value.id!==item.id))}><X/></button></span>)}{pendingImages.map(image=><span className="chip" key={image.id}><img className="pending-image-preview" src={`data:${image.mimeType};base64,${image.data}`} alt=""/>{image.name}<button aria-label={`Remove ${image.name}`} onClick={()=>setPendingImages(items=>items.filter(value=>value.id!==image.id))}><X/></button></span>)}</div>}
        <textarea autoFocus value={composer} onChange={e=>setComposer(e.target.value)} onPaste={pasteImage} onKeyDown={e=>{if(e.key==="Enter"&&(e.metaKey||e.ctrlKey)){e.preventDefault();activateSendAction()}}} placeholder="Message the model…" disabled={!!generatingId}/></>}
        <div className="composer-toolbar"><div>
          {compactSelection.length?<ModelPicker providers={settings?.providers||[]} providerId={compactProviderId} model={compactModel} defaultProviderId={settings?.default_provider} defaultModel={settings?.default_model} ariaLabel="Compact model" disabled={compacting} onOpen={()=>void refreshModels()} onSelect={(providerId,model)=>setCompactModelChoice({conversationId:conversation.id,workspace:workspaceVersion.current,providerId,model})}/>:<>
          <button className="attach-button" title="Attach a copy" onClick={attach}><Paperclip/></button>
          <button className="attach-button" title="Add reference" aria-label="Add reference" onClick={()=>setReferenceDialogOpen(true)}>＋</button>
          <ModelPicker providers={settings?.providers||[]} providerId={conversation.default_provider} model={conversation.default_model} defaultProviderId={settings?.default_provider} defaultModel={settings?.default_model} pinning={modelPinning} onOpen={()=>void refreshModels()} onSelect={(default_provider,default_model)=>setConversation(current=>current?.id===conversation.id?{...current,default_provider,default_model,thinking_mode:preferredThinkingMode(default_provider,default_model)||"auto"}:current)} onPin={(providerId,model,pinned)=>void pinModel(providerId,model,pinned)}/>
          <ThinkingPicker mode={conversation.thinking_mode} modes={thinkingModes} disabled={!thinkingReady} unavailableReason={!thinkingReady?"Checking model capabilities…":currentThinkingOptions?.value.status==="unavailable"?"Could not check model capabilities. Your choice is preserved; select Auto to generate now.":currentThinkingOptions?.value.status==="unknown"?"Model capabilities are unknown; using provider default":thinkingModes.length===1?"This model does not expose thinking controls":undefined} onChange={thinking_mode=>{rememberThinkingMode(conversation.default_provider,conversation.default_model,thinking_mode);setConversation(current=>current?.id===conversation.id?{...current,thinking_mode}:current)}}/>
        </>}</div>{compactSelection.length?<div className="composer-compact-actions">{!compacting&&<button type="button" className="composer-compact-cancel" onClick={()=>{setCompactSelection([]);setCompactModelChoice(null)}}>Cancel</button>}<button type="button" className="send composer-compact-submit" onClick={compacting?()=>void stop():()=>void compact()} disabled={!compacting&&(compactSelection.length<2||busy||!compactProviderId||!compactModel||!compactThinkingReady)}>{compacting?<Square/>:<Sparkles/>}<span>{compacting?"Stop":"Compact"}</span></button></div>:<SendActions action={sendAction} generating={!!generatingId} busy={busy} canGenerate={thinkingCanGenerate} hasDraft={!!composer.trim()||!!pendingImages.length||!!pendingAttachments.length} canContinue={canContinue} pendingResponse={lastConversationalMessage?.role==="user"} onActionChange={setSendAction} onActivate={activateSendAction} onStop={()=>void stop()}/>}</div>
      </div><p className="composer-hint">{compactSelection.length?compactSelection.length===1?"Select the last message to compact a range":compactProvider?.local?"Selected range stays on this computer":"External providers receive the selected range":`⌘ Enter to run the selected action · ${provider?.local?"Context stays on this computer":"External providers receive the active context"}`}</p></div>}
    </div>{!conversation.archived&&contextOpen&&<ContextPanel conversation={conversation} provider={provider} generationActive={!!generatingId} close={()=>setContextOpen(false)} toggleMessage={toggleContextMessage} persist={next=>void persist(next)}/>}</div>:lockedTarget?<div className="no-selection locked-conversation"><LockKeyhole/><h1>Conversation is locked</h1><p>Enter the password to view its messages.</p><button className="primary" onClick={()=>setUnlockTarget(lockedTarget)}><UnlockKeyhole/>Unlock conversation</button></div>:<div className="no-selection"><MessageSquarePlus/><h1>No conversation selected</h1><button className="primary" onClick={create}>Create conversation</button></div>}</section>
    {error&&<div className="toast"><span>{error}</span><button className="icon" onClick={()=>setError("")}><X/></button></div>}
    {undoSnapshot?.id===conversation?.id&&!error&&<div className="toast undo-toast" role="status"><span>Conversation updated</span><button onClick={()=>void undoLastChange()}>Undo</button><button className="icon" aria-label="Dismiss" onClick={()=>setUndoSnapshot(null)}><X/></button></div>}
    {referenceDialogOpen&&<ReferenceDialog add={addReference} close={()=>setReferenceDialogOpen(false)}/>}
    {encryptDialogOpen&&<ConversationPasswordDialog mode="encrypt" submit={encryptConversation} close={()=>setEncryptDialogOpen(false)}/>}
    {unlockTarget&&<ConversationPasswordDialog mode="unlock" submit={unlockConversation} close={()=>setUnlockTarget(null)}/>}
    {pendingBranch&&<EncryptedBranchDialog submit={(encrypted,password)=>createBranch(pendingBranch,encrypted,password)} close={()=>setPendingBranch(null)}/>}
    {sidebarMenu&&<div className="context-menu" style={{left:sidebarMenu.x,top:sidebarMenu.y}} onClick={event=>event.stopPropagation()}>{sidebarMenu.kind!=="conversation"&&<><button onClick={()=>{const folder=sidebarMenu.path;setSidebarMenu(null);void createAtFolder(folder)}}><MessageSquarePlus/>New conversation</button><button onClick={()=>{setSelectedFolder(sidebarMenu.path);setSidebarMenu(null);setFolderDialogOpen(true)}}><FolderPlus/>New folder</button></>}{menuConversation&&<>{!menuConversation.archived&&<><button onClick={()=>{setSidebarForm({operation:"rename-conversation",path:menuConversation.id,value:menuConversation.title});setSidebarMenu(null)}}><Pencil/>Rename</button><button onClick={()=>{setSidebarForm({operation:"move-conversation",path:menuConversation.id,value:menuConversation.folder});setSidebarMenu(null)}}><FolderOpen/>Move to Folder</button><button onClick={()=>{setSidebarMenu(null);void openTagDialog(menuConversation.id)}}><Tag/>Edit Tags</button><button onClick={()=>void togglePinnedFromMenu(menuConversation.id)}><Pin/>{menuConversation.pinned?"Unpin":"Pin"}</button><div className="context-separator"/></>}<button onClick={()=>void archiveFromMenu(menuConversation.id)}>{menuConversation.archived?<ArchiveRestore/>:<Archive/>}{menuConversation.archived?"Restore":"Archive"}</button><div className="context-separator"/><button className="danger" onClick={()=>{setTrashTarget({kind:"conversation",path:menuConversation.id,name:menuConversation.title});setSidebarMenu(null)}}><Trash2/>Move to Trash…</button></>}{menuFolder&&<><div className="context-separator"/><button onClick={()=>{setSidebarForm({operation:"rename-folder",path:menuFolder.path,value:menuFolder.name});setSidebarMenu(null)}}><Pencil/>Rename folder</button><button className="danger" onClick={()=>{setTrashTarget({kind:"folder",path:menuFolder.path,name:menuFolder.name});setSidebarMenu(null)}}><Trash2/>Move to Trash</button></>}</div>}
    {folderDialogOpen&&<NewFolderDialog parent={selectedFolder} busy={folderBusy} submit={name=>void createFolder(name)} close={()=>!folderBusy&&setFolderDialogOpen(false)}/>}
    {sidebarForm&&<SidebarFormDialog state={sidebarForm} folders={folders} busy={busy} submit={value=>void submitSidebarForm(value)} close={()=>!busy&&setSidebarForm(null)}/>}
    {trashTarget&&<Modal title={draftIdRef.current===trashTarget.path?`Discard “${trashTarget.name}”?`:`Move “${trashTarget.name}” to Trash?`} close={()=>!busy&&setTrashTarget(null)}><div className="settings-body"><p>{draftIdRef.current===trashTarget.path?"This unsaved conversation will be discarded.":trashTarget.kind==="folder"?"The folder and all active conversations inside it will be moved to the system Trash.":"The conversation and its attachments will be moved to the system Trash."}</p></div><footer className="modal-footer"><button onClick={()=>setTrashTarget(null)} disabled={busy}>Cancel</button><button className="danger-button" onClick={()=>void confirmTrash()} disabled={busy}>{busy?"Moving…":draftIdRef.current===trashTarget.path?"Discard":"Move to Trash"}</button></footer></Modal>}
    {tagsOpen&&<Modal title="Manage tags" close={()=>!busy&&setTagsOpen(false)}><div className="settings-body"><p>Tags are stored with conversations in this workspace. Deleting a tag removes it from every conversation, including archived and encrypted ones.</p><div className="tag-manager-list">{allTags.map(item=><div className="tag-manager-row" key={tagKey(item.name)}><Tag/><span>{item.name}</span><small>{item.count} {item.count===1?"conversation":"conversations"}</small><button className="danger-link" disabled={busy} onClick={()=>void deleteTag(item.name)}><Trash2/>Delete</button></div>)}{!allTags.length&&<p>No tags yet. Open a conversation to add one.</p>}</div></div><footer className="modal-footer"><button onClick={()=>{setTagsOpen(false);openTagDialog()}} disabled={!conversation||conversation.archived}>Add to current conversation</button><button onClick={()=>setTagsOpen(false)}>Done</button></footer></Modal>}
    {tagsDialogOpen&&tagsDialogTarget&&<Modal title="Tags" close={()=>!busy&&setTagsDialogOpen(false)}><div className="settings-body"><section><TagEditor tags={detailTags} catalog={allTags.map(item=>item.name)} onChange={setDetailTags}/></section></div><footer className="modal-footer"><button onClick={()=>setTagsDialogOpen(false)} disabled={busy}>Cancel</button><button className="primary" disabled={busy} onClick={async()=>{if(tagsDialogTarget.id===conversation?.id){if(await persist({...conversation,tags:detailTags}))setTagsDialogOpen(false)}else{setBusy(true);try{await api.save({...tagsDialogTarget,tags:detailTags});await refresh(activeId);setTagsDialogOpen(false)}catch(e){setError(errorMessage(e))}finally{setBusy(false)}}}}>Save</button></footer></Modal>}
    {workspaceDialogOpen&&settings&&<WorkspaceDialog settings={settings} busy={busy} create={createWorkspace} openWorkspace={openWorkspace} forget={forgetWorkspace} show={showWorkspace} close={()=>setWorkspaceDialogOpen(false)}/>}
    {settingsOpen&&settings&&<SettingsDialog value={settings} availableModels={availableModels} manageWorkspaces={()=>{setSettingsOpen(false);setWorkspaceDialogOpen(true)}} preview={input=>setSettingsPreview({...settings,...input,providers:settings.providers})} close={()=>{setSettingsPreview(null);setSettingsOpen(false)}} save={async input=>{
      try{
        const previousRoot=settings.workspace_root;if(input.workspace_root!==previousRoot){workspaceVersion.current++;loadSequence.current++;listSequence.current++;activeIdRef.current=""}const next=await api.saveSettings(input);setSettings(next);setSettingsRevision(value=>value+1);setSettingsPreview(null);setColorModeOverride(null);setSettingsOpen(false);
        if(next.workspace_root!==previousRoot){setConversation(null);setActiveId("");setSelectedFolder("");setArchiveView(false);localStorage.removeItem("chatmark-active-conversation")}
        await refresh();
      }catch(e){setError(errorMessage(e))}
    }}/>}
  </main>;
}
