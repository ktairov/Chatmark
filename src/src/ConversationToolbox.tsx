import { useEffect, useRef, useState } from "react";
import { Archive, Clock, Download, FolderOpen, KeyRound, LockKeyhole, MoreHorizontal, Pin, RotateCcw, Trash2, UnlockKeyhole } from "lucide-react";
import "./conversation-toolbox.css";

export function ConversationToolbox({pinned,encrypted,hasHidden,createdAt,updatedAt,onMove,onPin,onArchive,onToggleEncryption,onExport,onRestoreHidden,onChangePassword,onRemoveEncryption,onTrash,onSchedule}:{
  pinned:boolean;encrypted:boolean;hasHidden:boolean;createdAt:string;updatedAt:string;
  onMove:()=>void;onPin:()=>void;onArchive:()=>void;onToggleEncryption:()=>void;onExport:()=>void;onRestoreHidden:()=>void;
  onChangePassword:()=>void;onRemoveEncryption:()=>void;onTrash:()=>void;
  onSchedule?:()=>void;
}){
  const [open,setOpen]=useState(false);
  const root=useRef<HTMLDivElement>(null);
  useEffect(()=>{
    if(!open)return;
    const outside=(event:PointerEvent)=>{if(!root.current?.contains(event.target as Node))setOpen(false)};
    const escape=(event:KeyboardEvent)=>{if(event.key==="Escape")setOpen(false)};
    document.addEventListener("pointerdown",outside);
    document.addEventListener("keydown",escape);
    return()=>{document.removeEventListener("pointerdown",outside);document.removeEventListener("keydown",escape)};
  },[open]);
  const choose=(action:()=>void)=>{setOpen(false);action()};
  return <div className="conversation-toolbox" ref={root}>
    <button className="icon" aria-label="Conversation actions" aria-haspopup="menu" aria-expanded={open} title="Conversation actions" onClick={()=>setOpen(value=>!value)}><MoreHorizontal/></button>
    {open&&<div className="conversation-toolbox-menu" role="menu" aria-label="Conversation actions">
      <button role="menuitem" onClick={()=>choose(onMove)}><FolderOpen/>Move to Folder</button>
      <button role="menuitem" onClick={()=>choose(onPin)}><Pin/>{pinned?"Unpin":"Pin"}</button>
      {!encrypted&&onSchedule&&<button role="menuitem" onClick={()=>choose(onSchedule)}><Clock/>Schedule task…</button>}
      <div className="conversation-toolbox-separator"/>
      <button role="menuitem" onClick={()=>choose(onArchive)}><Archive/>Archive</button>
      <button role="menuitem" onClick={()=>choose(onToggleEncryption)}>{encrypted?<UnlockKeyhole/>:<LockKeyhole/>}{encrypted?"Lock now":"Encrypt conversation…"}</button>
      <div className="conversation-toolbox-separator"/>
      <button role="menuitem" onClick={()=>choose(onExport)}><Download/>Export Conversation…</button>
      {(encrypted||hasHidden)&&<div className="conversation-toolbox-separator"/>}
      {encrypted&&<><button role="menuitem" onClick={()=>choose(onChangePassword)}><KeyRound/>Change Password…</button><button role="menuitem" onClick={()=>choose(onRemoveEncryption)}><UnlockKeyhole/>Remove Encryption</button></>}
      {hasHidden&&<button role="menuitem" onClick={()=>choose(onRestoreHidden)}><RotateCcw/>Restore Hidden Messages</button>}
      <div className="conversation-toolbox-separator"/>
      <button role="menuitem" className="danger" onClick={()=>choose(onTrash)}><Trash2/>Move to Trash…</button>
      <div className="conversation-toolbox-meta">Created {new Date(createdAt).toLocaleDateString()} · Updated {new Date(updatedAt).toLocaleDateString()}</div>
    </div>}
  </div>;
}
