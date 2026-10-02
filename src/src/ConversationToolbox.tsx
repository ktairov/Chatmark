import { useEffect, useRef, useState } from "react";
import { Download, KeyRound, MoreHorizontal, Pin, RotateCcw, Tag, UnlockKeyhole } from "lucide-react";
import "./conversation-toolbox.css";

export function ConversationToolbox({pinned,archived,encrypted,hasHidden,createdAt,updatedAt,onTags,onExport,onPin,onRestoreHidden,onChangePassword,onRemoveEncryption}:{
  pinned:boolean;archived:boolean;encrypted:boolean;hasHidden:boolean;createdAt:string;updatedAt:string;
  onTags:()=>void;onExport:()=>void;onPin:()=>void;onRestoreHidden:()=>void;
  onChangePassword:()=>void;onRemoveEncryption:()=>void;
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
      <button role="menuitem" onClick={()=>choose(onTags)}><Tag/>Edit tags</button>
      {!archived&&<button role="menuitem" onClick={()=>choose(onPin)}><Pin/>{pinned?"Unpin conversation":"Pin conversation"}</button>}
      <button role="menuitem" onClick={()=>choose(onExport)}><Download/>Export conversation</button>
      {hasHidden&&<><div className="conversation-toolbox-separator"/><button role="menuitem" onClick={()=>choose(onRestoreHidden)}><RotateCcw/>Restore hidden messages</button></>}
      {encrypted&&<><div className="conversation-toolbox-separator"/><button role="menuitem" onClick={()=>choose(onChangePassword)}><KeyRound/>Change password</button><button role="menuitem" onClick={()=>choose(onRemoveEncryption)}><UnlockKeyhole/>Remove encryption</button></>}
      <div className="conversation-toolbox-meta">Created {new Date(createdAt).toLocaleDateString()} · Updated {new Date(updatedAt).toLocaleDateString()}</div>
    </div>}
  </div>;
}
