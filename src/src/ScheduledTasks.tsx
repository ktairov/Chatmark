import { useEffect, useRef, useState } from "react";
import { Clock, MoreHorizontal } from "lucide-react";
import { api, type ScheduledTask, type TaskView } from "./api";
import { GenerationIndicator } from "./GenerationIndicator";
import type { AppSettings } from "./model";
import "./scheduled-tasks.css";

export function TaskList({tasks,activeId,onSelect,onEdit,onChange,onError}:{tasks:TaskView[];activeId:string;onSelect:(id:string)=>void;onEdit:(task:ScheduledTask)=>void;onChange:()=>void;onError:(error:unknown)=>void}) {
  const [menu,setMenu]=useState<string|null>(null);
  const root=useRef<HTMLDivElement>(null);
  const [pending,setPending]=useState<string|null>(null);
  useEffect(()=>{if(!menu)return;const outside=(event:PointerEvent)=>{if(!root.current?.contains(event.target as Node))setMenu(null)};const escape=(event:KeyboardEvent)=>{if(event.key==="Escape")setMenu(null)};document.addEventListener("pointerdown",outside);document.addEventListener("keydown",escape);return()=>{document.removeEventListener("pointerdown",outside);document.removeEventListener("keydown",escape)}},[menu]);
  const action=async(task:TaskView,run:()=>Promise<void>)=>{setMenu(null);setPending(task.id);try{await run();onChange()}catch(error){onError(error)}finally{setPending(null)}};
  return <div className="task-list" ref={root}>
    {!tasks.length&&<p className="empty-list">No scheduled tasks. Use “Schedule task…” in a conversation’s menu.</p>}
    {tasks.map(task=>{const running=task.last_run?.status==="running";return <div key={task.id} className={`task-row ${task.conversation_id===activeId?"active":""}`}>
      <button className="task-select" onClick={()=>onSelect(task.conversation_id)}>{running?<GenerationIndicator label="Task running"/>:<Clock size={15}/>}<span><strong>{task.name}</strong><small>{running?"Running":!task.enabled?"Paused":!task.scheduler_registered?"Schedule not installed":task.next_run?new Date(task.next_run).toLocaleString():"No next run"}</small>{task.last_run?.error&&<small className="task-run-error" title={task.last_run.error}>{task.last_run.error}</small>}</span></button>
      <button className="icon" aria-label={`Actions for ${task.name}`} aria-haspopup="menu" aria-expanded={menu===task.id} onClick={()=>setMenu(menu===task.id?null:task.id)}><MoreHorizontal/></button>
      {menu===task.id&&<div className="task-menu" role="menu"><button role="menuitem" disabled={running||pending===task.id} onClick={()=>void action(task,()=>api.runTask(task.id))}>Run now</button><button role="menuitem" disabled={running} onClick={()=>{setMenu(null);onEdit(task)}}>Schedule…</button><button role="menuitem" disabled={pending===task.id||(running&&!task.enabled)} onClick={()=>void action(task,()=>api.enableTask(task.id,!task.enabled))}>{task.enabled?"Pause":"Resume"}</button><button role="menuitem" className="danger" disabled={running||pending===task.id} onClick={()=>{if(window.confirm(`Delete task “${task.name}”? The conversation will be kept.`))void action(task,()=>api.deleteTask(task.id))}}>Delete task…</button></div>}
    </div>})}
  </div>;
}

export function TaskDialog({initial,settings,onSaved,onClose}:{initial:ScheduledTask;settings:AppSettings|null;onSaved:()=>void;onClose:()=>void}) {
  const [task,setTask]=useState(initial);const [busy,setBusy]=useState(false);const [error,setError]=useState("");
  const provider=settings?.providers.find(item=>item.id===task.provider_id);
  const save=async()=>{setBusy(true);setError("");try{await api.saveTask(task);onSaved()}catch(error){setError(String(error))}finally{setBusy(false)}};
  return <div className="modal-backdrop"><section className="modal task-dialog" role="dialog" aria-modal="true" aria-label="Schedule task"><header><h2>Schedule task</h2><button className="icon" aria-label="Close" disabled={busy} onClick={onClose}>×</button></header><form onSubmit={event=>{event.preventDefault();void save()}}><div className="task-form">
    <label>Name<input value={task.name} maxLength={200} required disabled={busy} onChange={event=>setTask({...task,name:event.target.value})}/></label>
    <label>Prompt<textarea value={task.prompt} required maxLength={60000} disabled={busy} onChange={event=>setTask({...task,prompt:event.target.value})}/></label>
    <div className="task-calendar"><label>Repeat<select value={task.schedule.frequency} disabled={busy} onChange={event=>setTask({...task,schedule:{...task.schedule,frequency:event.target.value as "daily"|"weekly"}})}><option value="daily">Daily</option><option value="weekly">Weekly</option></select></label><label>Local time<input type="time" value={task.schedule.time} required disabled={busy} onChange={event=>setTask({...task,schedule:{...task.schedule,time:event.target.value}})}/></label></div>
    {task.schedule.frequency==="weekly"&&<fieldset className="task-days"><legend>Days</legend>{["Sun","Mon","Tue","Wed","Thu","Fri","Sat"].map((day,index)=><label key={day}><input type="checkbox" checked={task.schedule.days.includes(index)} disabled={busy} onChange={event=>setTask({...task,schedule:{...task.schedule,days:event.target.checked?[...task.schedule.days,index]:task.schedule.days.filter(value=>value!==index)}})}/>{day}</label>)}</fieldset>}
    <label className="task-checkbox"><input type="checkbox" checked={task.enabled} disabled={busy} onChange={event=>setTask({...task,enabled:event.target.checked})}/>Enable schedule</label>
    <div className="task-summary"><strong>{provider?.name||task.provider_id} · {provider?.model_names?.[task.model]||task.model}</strong><p>Thinking: {task.thinking_mode||"Auto"} · Skills: {task.skill_ids.length} · File tools: {task.files_enabled?"On":"Off"} · Web tools: {task.web_enabled?"On":"Off"}</p><p>These settings are copied from the conversation and stay fixed for this task. Its current messages and system prompt are used at each run.</p><p>Runs in the background, even with Chatmark closed. macOS may run a missed calendar trigger after waking; it cannot run while the Mac is off. External providers receive the conversation context.</p></div>
    {error&&<p className="task-error" role="alert">{error}</p>}
    </div><footer className="modal-footer"><button type="button" disabled={busy} onClick={onClose}>Cancel</button><button className="primary" disabled={busy||!task.name.trim()||!task.prompt.trim()||(task.schedule.frequency==="weekly"&&!task.schedule.days.length)} type="submit">{busy?"Saving…":"Save schedule"}</button></footer></form></section></div>;
}
