import { useEffect, useRef, useState } from "react";
import { BookOpen, X } from "lucide-react";
import type { Skill } from "./api";
import "./skills.css";

export function skillShortcutQuery(text:string):string|null {
  return text.match(/(?:^|\s)\/([^\/@\n]*)$/)?.[1]??null;
}

export function removeSkillShortcut(text:string):string {
  return text.replace(/(^|\s)\/[^\/@\n]*$/, "$1");
}

export function matchingSkills(skills:Skill[],query:string):Skill[] {
  return skills.filter(skill=>!skill.error&&`${skill.id} ${skill.name} ${skill.description}`.toLowerCase().includes(query.toLowerCase()));
}

export function SkillChips({ skills, permanent, once, onRemove, onToggle }:{
  skills:Skill[]; permanent:string[]; once:string[];
  onRemove:(id:string)=>void; onToggle:(id:string)=>void;
}) {
  const selected=[...new Set([...permanent,...once])];
  if (!selected.length) return null;
  return <div className="skill-chips">{selected.map(id=>{
    const skill=skills.find(skill=>skill.id===id&&!skill.error);
    const available=!!skill;
    const persistent=permanent.includes(id);
    return <span className={`skill-chip ${available?"":"missing"}`} key={id} title={available?"":"Skill is unavailable in this workspace"}>
      <BookOpen/><span>{skill?.name||id}{!available&&" · missing"}</span>
      <button type="button" onClick={()=>onToggle(id)} title={persistent?"Use for next reply only":"Use throughout this conversation"}>{persistent?"Conversation":"Next reply"}</button>
      <button type="button" aria-label={`Remove ${id}`} onClick={()=>onRemove(id)}><X/></button>
    </span>;
  })}</div>;
}

export function SkillPicker({ skills, permanent, once, text, onTextChange, onAdd }:{
  skills:Skill[]; permanent:string[]; once:string[]; text:string;
  onTextChange:(text:string)=>void; onAdd:(id:string)=>void;
}) {
  const [open,setOpen]=useState(false);
  const [query,setQuery]=useState("");
  const [dismissedShortcutText,setDismissedShortcutText]=useState<string|null>(null);
  const root=useRef<HTMLDivElement>(null);
  const shortcut=skillShortcutQuery(text);
  const visible=open||(shortcut!==null&&dismissedShortcutText!==text);
  const filter=shortcut!==null?shortcut:query;
  const matches=matchingSkills(skills,filter);
  const selected=[...new Set([...permanent,...once])];
  const choose=(id:string)=>{onAdd(id);if(shortcut!==null)onTextChange(removeSkillShortcut(text));setOpen(false);setQuery("")};
  const close=()=>{setOpen(false);if(shortcut!==null)setDismissedShortcutText(text)};
  useEffect(()=>{
    if(!visible)return;
    const closeOutside=(event:PointerEvent)=>{if(!root.current?.contains(event.target as Node))close()};
    document.addEventListener("pointerdown",closeOutside);
    return ()=>document.removeEventListener("pointerdown",closeOutside);
  },[visible,shortcut,text]);
  useEffect(()=>{
    if(shortcut===null||!visible)return;
    const keyboard=(event:KeyboardEvent)=>{
      if(event.key==="Escape"&&event.target instanceof HTMLTextAreaElement&&event.target.closest(".composer")){event.preventDefault();close()}
    };
    document.addEventListener("keydown",keyboard,true);
    return()=>document.removeEventListener("keydown",keyboard,true);
  },[shortcut,visible,text]);
  return <div className="skill-picker-anchor" ref={root}>
      <button type="button" className="attach-button skill-picker-button" aria-label="Skills" aria-haspopup="listbox" aria-expanded={visible} onClick={()=>visible?close():setOpen(true)} title="Select skills (/)"><BookOpen/></button>
      {visible&&<div className="skill-picker-menu" role="listbox" aria-label="Skills">
        {shortcut===null&&<input autoFocus placeholder="Search skills" value={query} onChange={event=>setQuery(event.target.value)} onKeyDown={event=>{if(event.key==="Escape")close()}}/>}
        {matches.map(skill=><button type="button" role="option" aria-selected={selected.includes(skill.id)} key={skill.id} onClick={()=>choose(skill.id)}><strong>{skill.name}</strong><small>{skill.description}</small></button>)}
        {!matches.length&&<p>No matching skills. Add one in Settings → Skills.</p>}
      </div>}
  </div>;
}
