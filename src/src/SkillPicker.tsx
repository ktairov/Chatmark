import { useI18n } from "./i18n";
import { useEffect, useRef, useState, type RefObject } from "react";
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
  const {t}=useI18n();
  const selected=[...new Set([...permanent,...once])];
  if (!selected.length) return null;
  return <div className="skill-chips">{selected.map(id=>{
    const skill=skills.find(skill=>skill.id===id&&!skill.error);
    const available=!!skill;
    const persistent=permanent.includes(id);
    return <span className={`skill-chip ${available?"":"missing"}`} key={id} title={available ? "" : t("Skill is unavailable in this workspace")}>
      <BookOpen/><span>{skill?.name || id}{!available && t(" · missing")}</span>
      <button type="button" onClick={()=>onToggle(id)} title={persistent ? t("Use for next reply only") : t("Use throughout this conversation")}>{persistent ? t("Conversation") : t("Next reply")}</button>
      <button type="button" aria-label={t("Remove {value0}",{value0:id})} onClick={()=>onRemove(id)}><X/></button>
    </span>;
  })}</div>;
}

export function SkillPicker({ skills, permanent, once, text, onTextChange, onAdd, inputRef }:{
  skills:Skill[]; permanent:string[]; once:string[]; text:string;
  onTextChange:(text:string)=>void; onAdd:(id:string)=>void;
  inputRef:RefObject<HTMLTextAreaElement|null>;
}) {
  const {t}=useI18n();
  const [open,setOpen]=useState(false);
  const [query,setQuery]=useState("");
  const [active,setActive]=useState(0);
  const [dismissedShortcutText,setDismissedShortcutText]=useState<string|null>(null);
  const root=useRef<HTMLDivElement>(null);
  const shortcut=skillShortcutQuery(text);
  const visible=open||(shortcut!==null&&dismissedShortcutText!==text);
  const filter=shortcut!==null?shortcut:query;
  const matches=matchingSkills(skills,filter);
  const selected=[...new Set([...permanent,...once])];
  const index=Math.min(active,Math.max(0,matches.length-1));
  const choose=(id:string)=>{onAdd(id);if(shortcut!==null)onTextChange(removeSkillShortcut(text));setDismissedShortcutText(null);setOpen(false);setQuery("");setActive(0);inputRef.current?.focus()};
  const close=()=>{setOpen(false);if(shortcut!==null)setDismissedShortcutText(text)};
  useEffect(()=>{
    // Dismiss only this input attempt, not future occurrences of the same slash text.
    if(dismissedShortcutText!==null&&dismissedShortcutText!==text)setDismissedShortcutText(null);
  },[text,dismissedShortcutText]);
  useEffect(()=>{
    if(!visible)return;
    const closeOutside=(event:PointerEvent)=>{if(!root.current?.contains(event.target as Node)&&!(shortcut!==null&&event.target===inputRef.current))close()};
    document.addEventListener("pointerdown",closeOutside);
    return ()=>document.removeEventListener("pointerdown",closeOutside);
  },[visible,shortcut,text]);
  useEffect(()=>{
    if(!visible)return;
    const keyboard=(event:KeyboardEvent)=>{
      if(event.isComposing||event.metaKey||event.ctrlKey||event.altKey)return;
      if(!(shortcut!==null&&event.target===inputRef.current)&&!root.current?.contains(event.target as Node))return;
      if(event.key==="Escape"){event.preventDefault();event.stopPropagation();close();inputRef.current?.focus()}
      else if(event.key==="ArrowDown"||event.key==="ArrowUp"){event.preventDefault();event.stopPropagation();setActive(matches.length?(index+(event.key==="ArrowDown"?1:-1)+matches.length)%matches.length:0)}
      else if(event.key==="Enter"&&matches.length){event.preventDefault();event.stopPropagation();choose(matches[index].id)}
    };
    document.addEventListener("keydown",keyboard,true);
    return()=>document.removeEventListener("keydown",keyboard,true);
  },[shortcut,visible,text,matches,index,inputRef]);
  useEffect(()=>setActive(0),[filter,visible]);
  useEffect(()=>{if(visible)root.current?.querySelector('[data-highlighted="true"]')?.scrollIntoView?.({block:"nearest"})},[index,visible,filter]);
  return <div className="skill-picker-anchor" ref={root}>
      <button type="button" className="attach-button skill-picker-button" aria-label={t("Skills")} aria-haspopup="listbox" aria-expanded={visible} onClick={()=>visible?close():setOpen(true)} title={t("Select skills (/)")}><BookOpen/></button>
      {visible && <div className="skill-picker-menu" role="listbox" aria-label={t("Skills")}>
        {shortcut===null&&<input autoFocus placeholder={t("Search skills")} value={query} onChange={event=>setQuery(event.target.value)} onKeyDown={event=>{if(event.key==="Escape")close()}}/>}
        {matches.map((skill,position)=><button type="button" role="option" aria-selected={selected.includes(skill.id)} data-highlighted={position===index} key={skill.id} onMouseEnter={()=>setActive(position)} onClick={()=>choose(skill.id)}><strong>{skill.name}</strong><small>{skill.description}</small></button>)}
        {!matches.length&&<p>{t("No matching skills. Add one in Settings → Skills.")}</p>}
      </div>}
  </div>;
}
