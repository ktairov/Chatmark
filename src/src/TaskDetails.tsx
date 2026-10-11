import { useEffect, useState, type ReactNode } from "react";
import { api, type ScheduledTask, type TaskRun, type TaskView } from "./api";
import type { Conversation } from "./model";
import { MarkdownContent } from "./MarkdownContent";
import "./scheduled-tasks.css";

export function TaskDetails({task,onEdit,onOpenConversation,onChange,sidebarToggle}: {
  task: TaskView;
  onEdit: (task: ScheduledTask) => void;
  onOpenConversation: (id: string) => void;
  onChange: () => void;
  sidebarToggle?: ReactNode;
}) {
  const [runs,setRuns] = useState<TaskRun[]>([]);
  const [chat,setChat] = useState<Conversation|null>(null);
  const [selectedRun,setSelectedRun] = useState<string|null>(null);
  const [error,setError] = useState("");
  const [pending,setPending] = useState(false);
  const [loading,setLoading] = useState(true);
  useEffect(() => {
    let cancelled = false;
    void Promise.all([api.taskRuns(task.id),api.load(task.conversation_id)]).then(([history,conversation]) => {
      if(cancelled)return;
      setRuns(history);setChat(conversation);setError("");setLoading(false);
    }).catch(error => {if(!cancelled){setError(String(error));setLoading(false);}});
    return () => {cancelled=true;};
  },[task.id,task.conversation_id,task.last_run?.id,task.last_run?.status,task.last_run?.finished_at]);
  const run = runs.find(item=>item.id===selectedRun) || runs[0];
  const result = run && chat?.messages.find(message=>message.id===`task-${task.id}-${run.id}-assistant`);
  const running = task.last_run?.status==="running"||task.last_run?.status==="queued";
  const action = async (execute:()=>Promise<void>) => {
    setPending(true);setError("");
    try {await execute();onChange();}catch(error){setError(String(error));}finally{setPending(false);}
  };
  return <section className="task-details" aria-label="Task details">
    <header className="topbar">{sidebarToggle}<h1>{task.name}</h1><button disabled={running||pending} onClick={()=>onEdit(task)}>Edit task</button><button disabled={running||pending} onClick={()=>void action(()=>api.runTask(task.id))}>Run now</button><button disabled={pending} onClick={()=>void action(()=>api.enableTask(task.id,!task.enabled))}>{task.enabled?"Pause":"Resume"}</button></header>
    <div className="task-details-body">
      <dl className="task-status"><div><dt>Schedule</dt><dd>{task.schedule.frequency} at {task.schedule.time} (local time){task.schedule.frequency==="weekly"&&` · ${task.schedule.days.map(day=>["Sun","Mon","Tue","Wed","Thu","Fri","Sat"][day]).join(", ")}`}</dd></div><div><dt>Next run</dt><dd>{!task.enabled?"Paused":!task.scheduler_registered?"Schedule not installed":task.next_run?new Date(task.next_run).toLocaleString():"Not scheduled"}</dd></div><div><dt>Destination</dt><dd><button onClick={()=>onOpenConversation(task.conversation_id)}>{chat?.title||"Open conversation"}</button></dd></div></dl>
      <h2>Instruction</h2><p className="task-instruction">{task.prompt}</p>
      {error&&<p className="task-error" role="alert">{error}</p>}
      <h2>Run history</h2>
      {loading?<p>Loading runs…</p>:!runs.length?<p>No runs yet.</p>:<>
        <label className="task-run-select">Run<select value={run?.id||""} onChange={event=>setSelectedRun(event.target.value)}>{runs.map(item=><option key={item.id} value={item.id}>{new Date(item.started_at).toLocaleString()} · {item.status}</option>)}</select></label>
        <div className="task-run-status" role="status">{run?.status}{run?.finished_at&&` · Finished ${new Date(run.finished_at).toLocaleString()}`}</div>
        {run?.error&&<p className="task-error" role="alert">{run.error}</p>}
        <h2>Result</h2>{result?.content?<MarkdownContent onOpenLinkError={error=>setError(String(error))}>{result.content}</MarkdownContent>:<p>{run?.status==="unchanged"?"No significant changes. No messages were added to the conversation.":run?.status==="running"?"Running in the background. Open the destination conversation to see saved progress.":"No response was saved for this run."}</p>}
      </>}
    </div>
  </section>;
}
