import { useI18n } from "./i18n";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { api, type ScheduledTask, type TaskRun, type TaskView, type TaskProgress } from "./api";
import type { Conversation } from "./model";
import { MarkdownContent } from "./MarkdownContent";
import { ToolActivityList } from "./ToolActivityList";
import { CalendarCheck, Pencil, Play, Pause, Square } from "lucide-react";
import { TaskStatusIcon, taskStatus } from "./TaskStatusIcon";
import { GenerationCost } from "./GenerationCost";
import { GenerationActivity } from "./GenerationActivity";
import "./scheduled-tasks.css";

export function TaskDetails({task,onEdit,onOpenConversation,onChange,sidebarToggle}: {
  task: TaskView;
  onEdit: (task: ScheduledTask) => void;
  onOpenConversation: (id: string) => void;
  onChange: () => void;
  sidebarToggle?: ReactNode;
}) {
  const {t,locale}=useI18n();
  const [runs,setRuns] = useState<TaskRun[]>([]);
  const [chat,setChat] = useState<Conversation|null>(null);
  const [selectedRun,setSelectedRun] = useState<string|null>(null);
  const [error,setError] = useState("");
  const [pending,setPending] = useState(false);
  const [loading,setLoading] = useState(true);
  const [progress,setProgress] = useState<TaskProgress|null>(null);
  const [now,setNow] = useState(Date.now());
  const [stopPending,setStopPending] = useState(false);
  const changeRef=useRef(onChange);changeRef.current=onChange;
  useEffect(() => {
    let cancelled = false;
    setRuns([]);setChat(null);setError("");setLoading(true);
    if(task.error){setLoading(false);return;}
    void Promise.all([api.taskRuns(task.id),api.load(task.conversation_id)]).then(([history,conversation]) => {
      if(cancelled)return;
      setRuns(history);setChat(conversation);setError("");setLoading(false);
    }).catch(error => {if(!cancelled){setError(String(error));setLoading(false);}});
    return () => {cancelled=true;};
  },[task.id,task.conversation_id,task.error,task.last_run?.id,task.last_run?.status,task.last_run?.finished_at]);
  const run = runs.find(item=>item.id===selectedRun) || runs[0];
  const result = run && chat?.messages.find(message=>message.id===`task-${task.id}-${run.id}-assistant`);
  const running = task.last_run?.status==="running"||task.last_run?.status==="queued";
  useEffect(()=>{
    let cancelled=false;let fetching=false;
    setProgress(null);
    if(!run)return;
    const poll=async()=>{if(fetching)return;fetching=true;try{const value=await api.taskProgress(task.id,run.id);if(!cancelled){setProgress(value);setNow(Date.now());}}catch(error){if(!cancelled)setError(String(error));}finally{fetching=false;}};
    void poll();
    const timer=running?window.setInterval(()=>void poll(),1000):null;
    return()=>{cancelled=true;if(timer!==null)window.clearInterval(timer);};
  },[task.id,run?.id,running]);
  useEffect(()=>{setStopPending(false);},[task.last_run?.id,task.last_run?.status]);
  useEffect(()=>{
    let cancelled=false;
    if(task.unread&&task.last_run?.finished_at)void api.markTaskRead(task.id,task.last_run.id).then(()=>{if(!cancelled)changeRef.current();}).catch(error=>{if(!cancelled)setError(String(error));});
    return()=>{cancelled=true;};
  },[task.id,task.unread,task.last_run?.id,task.last_run?.finished_at]);
  const scopedProgress=progress?.run_id===run?.id?progress:null;
  const duration=Math.max(0,Math.round(((run?.finished_at?Date.parse(run.finished_at):now)-Date.parse(scopedProgress?.started_at||run?.started_at||new Date().toISOString()))/1000));
  const liveContent=scopedProgress?.content||"";
  const action = async (execute:()=>Promise<void>) => {
    setPending(true);setError("");
    try {await execute();onChange();}catch(error){setError(String(error));}finally{setPending(false);}
  };
  return <section className="task-details" aria-label={t("Task details")}>
    <header className="topbar">
      {sidebarToggle}<TaskStatusIcon status={taskStatus(task)}/><h1>{task.name}</h1>
      <button className="icon" aria-label={t("Edit task")} title={t("Edit task")} disabled={!!task.error||running||pending} onClick={()=>onEdit(task)}><Pencil aria-hidden="true"/></button>
      {running ? <button className="icon" aria-label={stopPending ? t("Stopping…") : t("Stop")} title={stopPending ? t("Stopping…") : t("Stop")} disabled={pending||stopPending} onClick={()=>void action(async()=>{await api.stopTask(task.id,task.last_run!.id);setStopPending(true);})}><Square aria-hidden="true"/></button> : <button className="icon" aria-label={t("Run now")} title={t("Run now")} disabled={!!task.error||pending} onClick={()=>void action(()=>api.runTask(task.id))}><Play aria-hidden="true"/></button>}
      <button className="icon" aria-label={task.enabled ? t("Pause") : t("Resume")} disabled={!!task.error||pending||running} title={running ? t("Stop the active run before changing its schedule") : task.enabled ? t("Pause schedule") : t("Resume schedule")} onClick={()=>void action(()=>api.enableTask(task.id,!task.enabled))}>{task.enabled ? <Pause aria-hidden="true"/> : <CalendarCheck aria-hidden="true"/>}</button>
    </header>
    <div className="task-details-body">
      <dl className="task-status"><div><dt>{t("Schedule")}</dt><dd>{task.schedule.frequency==="interval" ? t("Every {value0} minute{value1}",{value0:task.schedule.interval_minutes,value1:task.schedule.interval_minutes===1 ? "" : t("s")}) : t("{value0} at {value1} (local time)",{value0:t(task.schedule.frequency),value1:task.schedule.time})}{task.schedule.frequency==="weekly" && ` · ${task.schedule.days.map(day=>["Sun","Mon","Tue","Wed","Thu","Fri","Sat"][day]).join(", ")}`}</dd></div><div><dt>{t("Next run")}</dt><dd>{!task.enabled ? t("Paused") : !task.scheduler_registered ? t("Schedule not installed") : task.next_run ? new Date(task.next_run).toLocaleString(locale) : t("Not scheduled")}</dd></div><div><dt>{t("Destination")}</dt><dd><button onClick={()=>onOpenConversation(task.conversation_id)}>{chat?.title || t("Open conversation")}</button></dd></div></dl>
      <h2>{t("Instruction")}</h2><p className="task-instruction">{task.prompt}</p>
      {(task.error||error) && <p className="task-error" role="alert">{task.error||error}</p>}
      <h2>{t("Run history")}</h2>
      {task.error ? null : loading ? <p>{t("Loading runs…")}</p> : !runs.length ? (error ? null : <p>{t("No runs yet.")}</p>) : <>
        <label className="task-run-select">{t("Run")}<select value={run?.id||""} onChange={event=>setSelectedRun(event.target.value)}>{runs.map(item=><option key={item.id} value={item.id}>{new Date(item.started_at).toLocaleString(locale)} · {t(item.status)}</option>)}</select></label>
        <div className="task-run-status" role="status"><TaskStatusIcon status={run?.status||"scheduled"}/><span>{duration}{t("s")}{run?.finished_at && t(" · Finished {value0}",{value0:new Date(run.finished_at).toLocaleString(locale)})}</span></div>
        {run?.error&&<p className="task-error" role="alert">{run.error}</p>}
        <h2>{t("Result")}</h2>{run?.status==="unchanged"?<p>{t("No significant changes. No messages were added to the conversation.")}</p>:result?.content||liveContent?<MarkdownContent onOpenLinkError={error=>setError(String(error))}>{running&&run?.id===task.last_run?.id?liveContent||result?.content||"":result?.content||liveContent||""}</MarkdownContent>:<p>{run?.status==="queued" ? t("Waiting for the conversation to become available. No provider request has been sent.") : run?.status==="running" ? t("Waiting for model output…") : t("No response was saved for this run.")}</p>}
        <GenerationCost cost={result?.cost} label={result?.error||result?.interrupted ? "Reported cost so far (USD)" : "Response cost (USD)"}/>
        {!!scopedProgress?.tools.length&&<ToolActivityList items={scopedProgress.tools} active={running&&run?.id===task.last_run?.id}/>}
        <GenerationActivity active={task.last_run?.status==="running"&&run?.id===task.last_run.id&&run?.status==="running"} tools={scopedProgress?.tools} status={scopedProgress?.generation_status}/>
      </>}
    </div>
  </section>;
}
