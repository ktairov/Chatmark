import { useI18n } from "./i18n";
import { useEffect, useRef, useState } from "react";
import { MoreHorizontal } from "lucide-react";
import { api, type ScheduledTask, type TaskView, type Skill } from "./api";
import { TaskStatusIcon, taskStatus } from "./TaskStatusIcon";
import type { AppSettings } from "./model";
import type { ConversationMeta } from "./model";
import { ReferencePicker } from "./ReferencePicker";
import { TaskExecutionSettings } from "./TaskExecutionSettings";
import "./scheduled-tasks.css";

export function TaskList({tasks,activeId,onSelect,onEdit,onChange,onError}:{tasks:TaskView[];activeId:string;onSelect:(id:string)=>void;onEdit:(task:ScheduledTask)=>void;onChange:()=>void;onError:(error:unknown)=>void}) {
  const {t,locale}=useI18n();
  const [menu,setMenu]=useState<string|null>(null);
  const root=useRef<HTMLDivElement>(null);
  const [pending,setPending]=useState<string|null>(null);
  useEffect(()=>{if(!menu)return;const outside=(event:PointerEvent)=>{if(!root.current?.contains(event.target as Node))setMenu(null)};const escape=(event:KeyboardEvent)=>{if(event.key==="Escape")setMenu(null)};document.addEventListener("pointerdown",outside);document.addEventListener("keydown",escape);return()=>{document.removeEventListener("pointerdown",outside);document.removeEventListener("keydown",escape)}},[menu]);
  const action=async(task:TaskView,run:()=>Promise<void>)=>{setMenu(null);setPending(task.id);try{await run();onChange()}catch(error){onError(error)}finally{setPending(null)}};
  return <div className="task-list" ref={root}>
    {!tasks.length && <p className="empty-list">{t("No scheduled tasks. Use “Schedule task…” in a conversation’s menu.")}</p>}
    {tasks.map(task=>{const queued=task.last_run?.status==="queued";const running=task.last_run?.status==="running"||queued;return <div key={task.id} className={`task-row ${task.id===activeId?"active":""}`}>
      <button className="task-select" onClick={()=>onSelect(task.id)}><span className="task-status-icon"><TaskStatusIcon status={taskStatus(task)}/></span><span><strong>{task.name}{task.unread && <span className="task-unread" aria-label={t("Unread task result")}/>}</strong><small>{task.error ? t("Failed") : queued ? t("Queued · waiting for conversation") : running ? t("Running") : !task.enabled ? t("Paused") : !task.scheduler_registered ? t("Schedule not installed") : task.next_run ? new Date(task.next_run).toLocaleString(locale) : t("No next run")}</small>{task.last_run?.status==="unchanged" && <small>{t("Last run: no significant changes")}</small>}{task.error && <small className="task-run-error" title={task.error}>{task.error}</small>}{task.last_run?.error && <small className="task-run-error" title={task.last_run.error}>{task.last_run.error}</small>}</span></button>
      <button className="icon" aria-label={t("Actions for {value0}",{value0:task.name})} aria-haspopup="menu" aria-expanded={menu===task.id} onClick={()=>setMenu(menu===task.id?null:task.id)}><MoreHorizontal/></button>
      {menu===task.id && <div className="task-menu" role="menu"><button role="menuitem" disabled={!!task.error||running||pending===task.id} onClick={()=>void action(task,()=>api.runTask(task.id))}>{t("Run now")}</button><button role="menuitem" disabled={!!task.error||running} onClick={()=>{setMenu(null);onEdit(task)}}>{t("Schedule…")}</button><button role="menuitem" disabled={!!task.error||pending===task.id||running} onClick={()=>void action(task,()=>api.enableTask(task.id,!task.enabled))}>{task.enabled ? t("Pause") : t("Resume")}</button><button role="menuitem" className="danger" disabled={!!task.error||running||pending===task.id} onClick={()=>{if(window.confirm(t("Delete task “{value0}”? The conversation will be kept.",{value0:task.name})))void action(task,()=>api.deleteTask(task.id))}}>{t("Delete task…")}</button></div>}
    </div>})}
  </div>;
}

export function TaskDialog({initial,settings,onSaved,onClose,conversations=[],skills=[]}:{initial:ScheduledTask;settings:AppSettings|null;onSaved:()=>void;onClose:()=>void;conversations?:ConversationMeta[];skills?:Skill[]}) {
  const {t,locale}=useI18n();
  const [task,setTask]=useState(()=>({...initial,files_enabled:initial.files_enabled||initial.web_enabled,web_enabled:initial.files_enabled||initial.web_enabled}));const [busy,setBusy]=useState(false);const [error,setError]=useState("");
  const [executionReady,setExecutionReady]=useState(false);
  const [referenceText,setReferenceText]=useState("");
  const referenceInput=useRef<HTMLTextAreaElement>(null);
  const provider=settings?.providers.find(item=>item.id===task.provider_id);
  const intervalValid=task.schedule.frequency!=="interval"||(Number.isInteger(task.schedule.interval_minutes)&&task.schedule.interval_minutes!>=1&&task.schedule.interval_minutes!<=525600);
  const save=async()=>{if(!executionReady||!intervalValid)return;setBusy(true);setError("");try{await api.saveTask(task);onSaved()}catch(error){setError(String(error))}finally{setBusy(false)}};
  return <div className="modal-backdrop"><section className="modal task-dialog" role="dialog" aria-modal="true" aria-label={t("Schedule task")}><header><h2>{t("Schedule task")}</h2><button className="icon" aria-label={t("Close")} disabled={busy} onClick={onClose}>×</button></header><form onSubmit={event=>{event.preventDefault();void save()}}><div className="task-form">
    <label>{t("Name")}<input value={task.name} maxLength={200} required disabled={busy} onChange={event=>setTask({...task,name:event.target.value})}/></label>
    <label>{t("Prompt")}<textarea value={task.prompt} required maxLength={60000} disabled={busy} onChange={event=>setTask({...task,prompt:event.target.value})}/></label>
    <label>{t("Result mode")}<select aria-label={t("Task result mode")} value={task.result_mode||"report"} disabled={busy} onChange={event=>setTask({...task,result_mode:event.target.value as "report"|"monitor",include_last_result:event.target.value==="monitor"?true:task.include_last_result})}><option value="report">{t("Report — save every result")}</option><option value="monitor">{t("Monitoring — save significant changes only")}</option></select></label>
    {task.result_mode==="monitor" && <p className="task-summary">{t("The first run establishes a baseline. Later runs compare findings with the last successful report; unchanged runs are recorded in history without adding messages.")}</p>}
    <fieldset className="task-context"><legend>{t("Run context")}</legend><p>{t("Each run uses this instruction, the system prompt and selected context. Later task reports are not included automatically.")}</p>
      <label className="task-checkbox"><input type="checkbox" checked={task.source_message_ids==null||task.source_message_ids.length>0} disabled={busy} onChange={event=>setTask({...task,source_message_ids:event.target.checked?undefined:[]})}/>{t("Include original discussion (up to 32,000 characters)")}</label>
      <label className="task-checkbox"><input type="checkbox" checked={task.include_last_result!==false} disabled={busy} onChange={event=>setTask({...task,include_last_result:event.target.checked})}/>{t("Include the last successful result (up to 6,000 characters)")}</label>
      <label>{t("Add a conversation or message")}<textarea ref={referenceInput} value={referenceText} placeholder={t("Type @ to choose context")} disabled={busy} onChange={event=>setReferenceText(event.target.value)}/></label>
      <ReferencePicker items={conversations} currentId="" text={referenceText} onTextChange={setReferenceText} inputRef={referenceInput} onAdd={(conversation,message)=>{
        const path=message?`${conversation.id}/${message.id}`:conversation.id;
        const references=task.context_references||[];
        if(references.some(reference=>reference.path===path))return;
        setTask({...task,context_references:[...references,{id:crypto.randomUUID(),name:message?`${conversation.title} · ${message.content.slice(0,60)}`:conversation.title,kind:message?"message":"conversation",path,copied:false}]});
      }}/>
      {(task.context_references||[]).map(reference=><div className="task-reference" key={reference.id}><span>{reference.name}</span><button type="button" disabled={busy} aria-label={t("Remove {value0}",{value0:reference.name})} onClick={()=>setTask({...task,context_references:task.context_references?.filter(item=>item.id!==reference.id)})}>×</button></div>)}
    </fieldset>
    <div className="task-calendar"><label>{t("Repeat")}<select aria-label={t("Repeat")} value={task.schedule.frequency} disabled={busy} onChange={event=>{const frequency=event.target.value as ScheduledTask["schedule"]["frequency"];setTask({...task,schedule:{...task.schedule,frequency,...(frequency==="interval"?{interval_minutes:task.schedule.interval_minutes||1}:{})}})}}><option value="daily">{t("Daily")}</option><option value="weekly">{t("Weekly")}</option><option value="interval">{t("Every N minutes")}</option></select></label>{task.schedule.frequency==="interval" ? <label>{t("Interval (minutes)")}<input aria-label={t("Interval (minutes)")} type="number" min={1} max={525600} step={1} required value={task.schedule.interval_minutes??""} disabled={busy} onChange={event=>setTask({...task,schedule:{...task.schedule,interval_minutes:event.target.value===""?undefined:Number(event.target.value)}})}/></label> : <label>{t("Local time")}<input type="time" value={task.schedule.time} required disabled={busy} onChange={event=>setTask({...task,schedule:{...task.schedule,time:event.target.value}})}/></label>}</div>
    {task.schedule.frequency==="interval" && <p className="task-summary">{t("Minimum interval: 1 minute. Launches are skipped while the Mac is asleep or this task is still running; they are not replayed. Frequent runs can incur provider and search API charges.")}</p>}
    {task.schedule.frequency==="weekly" && <fieldset className="task-days"><legend>{t("Days")}</legend>{["Sun","Mon","Tue","Wed","Thu","Fri","Sat"].map((day,index)=><label key={day}><input type="checkbox" checked={task.schedule.days.includes(index)} disabled={busy} onChange={event=>setTask({...task,schedule:{...task.schedule,days:event.target.checked?[...task.schedule.days,index]:task.schedule.days.filter(value=>value!==index)}})}/>{t(day)}</label>)}</fieldset>}
    <label className="task-checkbox"><input type="checkbox" checked={task.enabled} disabled={busy} onChange={event=>setTask({...task,enabled:event.target.checked})}/>{t("Enable schedule")}</label>
    <TaskExecutionSettings task={task} settings={settings} skills={skills} busy={busy} onChange={setTask} onReady={setExecutionReady}/>
    <div className="task-summary"><strong>{provider?.name || task.provider_id} · {provider?.model_names?.[task.model] || task.model}</strong><p>{t("Settings belong to this task; changing the destination’s model does not change future runs.")}</p><p>{t("Runs in the background, even with Chatmark closed.")}{" "}{task.schedule.frequency!=="interval" && t("macOS may run a missed calendar trigger after waking. ")}{t("It cannot run while the Mac is off. External providers receive the selected task context.")}</p></div>
    {error && <p className="task-error" role="alert">{error}</p>}
    </div><footer className="modal-footer"><button type="button" disabled={busy} onClick={onClose}>{t("Cancel")}</button><button className="primary" disabled={busy||!executionReady||!intervalValid||!task.name.trim()||!task.prompt.trim()||(task.schedule.frequency==="weekly"&&!task.schedule.days.length)} type="submit">{busy ? t("Saving…") : t("Save schedule")}</button></footer></form></section></div>;
}
