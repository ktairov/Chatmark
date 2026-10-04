import { useState } from "react";
import { BookOpen, X } from "lucide-react";
import type { Skill } from "./api";
import "./skills.css";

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
  const slash=text.startsWith("/")&&!text.includes("\n");
  const filter=slash?text.slice(1):query;
  const matches=skills.filter(skill=>!skill.error&&`${skill.id} ${skill.name} ${skill.description}`.toLowerCase().includes(filter.toLowerCase()));
  const selected=[...new Set([...permanent,...once])];
  const choose=(id:string)=>{onAdd(id);if(slash)onTextChange(text.replace(/^\/[^\s]*\s*/, ""));setOpen(false);setQuery("")};
  return <div className="skill-picker-anchor">
      <button type="button" className="attach-button skill-picker-button" aria-label="Skills" onClick={()=>setOpen(value=>!value)} title="Select skills"><BookOpen/></button>
      {(open||slash)&&<div className="skill-picker-menu" role="listbox" aria-label="Skills">
        {!slash&&<input autoFocus placeholder="Search skills" value={query} onChange={event=>setQuery(event.target.value)} onKeyDown={event=>{if(event.key==="Escape")setOpen(false)}}/>}
        {matches.map(skill=><button type="button" role="option" aria-selected={selected.includes(skill.id)} key={skill.id} onClick={()=>choose(skill.id)}><strong>{skill.name}</strong><small>{skill.description}</small></button>)}
        {!matches.length&&<p>No matching skills. Add one in Settings → Skills.</p>}
      </div>}
  </div>;
}
