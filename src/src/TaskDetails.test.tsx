// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import { TaskDetails } from "./TaskDetails";
import { api, type TaskView } from "./api";
import { conversationFixture, deferred } from "./test/fixtures";

vi.mock("./api",()=>({api:{taskRuns:vi.fn(),load:vi.fn(),runTask:vi.fn(),enableTask:vi.fn(),taskProgress:vi.fn(),markTaskRead:vi.fn(),stopTask:vi.fn()}}));
vi.mock("./MarkdownContent",()=>({MarkdownContent:({children}:{children:string})=><div className="markdown">{children}</div>}));
const task:TaskView={id:"task-one",name:"Daily research",conversation_id:"first",prompt:"Find new research",provider_id:"local",model:"test",thinking_mode:"auto",skill_ids:[],files_enabled:true,web_enabled:true,enabled:true,schedule:{frequency:"daily",time:"09:00",days:[]},created_at:"",updated_at:"",next_run:null,last_run:null,scheduler_registered:true};
const run={id:"run-one",started_at:"2026-10-10T09:00:00Z",finished_at:"2026-10-10T09:01:00Z",status:"completed" as const,error:null};
let host:HTMLDivElement;let root:Root;
beforeEach(()=>{vi.resetAllMocks();Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});host=document.createElement("div");document.body.append(host);root=createRoot(host);vi.mocked(api.taskRuns).mockResolvedValue([run]);vi.mocked(api.load).mockResolvedValue({...conversationFixture("first"),messages:[{...conversationFixture("first").messages[0],id:`task-${task.id}-${run.id}-assistant`,role:"assistant",content:"Only this task's result"}]});});
afterEach(async()=>{await act(async()=>root.unmount());host.remove();});
it("shows interval schedules with the next aligned run",async()=>{
  await act(async()=>root.render(<TaskDetails task={{...task,schedule:{...task.schedule,frequency:"interval",interval_minutes:1}}} onEdit={vi.fn()} onChange={vi.fn()} onOpenConversation={vi.fn()}/>));
  expect(host.textContent).toContain("Every 1 minute");
  expect(host.textContent).toContain("Next run");
  expect(host.textContent).not.toContain("interval at");
});
it("shows recovery progress for the active scheduled run",async()=>{
  const active={...run,status:"running" as const,finished_at:null};
  vi.mocked(api.taskRuns).mockResolvedValue([active]);
  vi.mocked(api.taskProgress).mockResolvedValue({run_id:run.id,content:"Partial report",reasoning:"",tools:[],started_at:run.started_at,updated_at:run.started_at,generation_status:"Restoring connection · 1/2"});
  await act(async()=>root.render(<TaskDetails task={{...task,last_run:active}} onEdit={vi.fn()} onChange={vi.fn()} onOpenConversation={vi.fn()}/>));
  expect(host.querySelector(".generation-activity")?.textContent).toBe("Restoring connection · 1/2");
  expect(host.querySelector(".markdown")?.textContent).toContain("Partial report");
});
beforeEach(()=>{vi.mocked(api.taskProgress).mockResolvedValue(null);vi.mocked(api.markTaskRead).mockResolvedValue();vi.mocked(api.stopTask).mockResolvedValue();});
it("shows streamed text and tools and stops the exact active run",async()=>{
  const active={...run,status:"running" as const,finished_at:null};
  vi.mocked(api.taskRuns).mockResolvedValue([active]);vi.mocked(api.load).mockResolvedValue({...conversationFixture("first"),messages:[]});
  vi.mocked(api.taskProgress).mockResolvedValue({run_id:run.id,content:"Partial research report",reasoning:"",started_at:run.started_at,updated_at:run.started_at,tools:[{call_id:"call",conversation_id:"first",workspace_root:"/workspace",message_id:"message",name:"search_files",target:"research",status:"completed",summary:"3 matching files"}]});
  await act(async()=>root.render(<TaskDetails task={{...task,last_run:active}} onEdit={vi.fn()} onChange={vi.fn()} onOpenConversation={vi.fn()}/>));
  expect(host.querySelector(".markdown")?.textContent).toBe("Partial research report");
  expect(host.textContent).toContain("Search files");
  expect(host.querySelector(".generation-activity")?.textContent).toBe("Generating response…");
  expect(host.querySelector<HTMLButtonElement>('[aria-label="Pause"]')?.disabled).toBe(true);
  await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Stop"]')!.click());
  expect(api.stopTask).toHaveBeenCalledWith(task.id,run.id);
  expect(host.querySelector<HTMLButtonElement>('[aria-label="Stopping…"]')?.disabled).toBe(true);
});
it("uses labeled icon-only toolbar actions and status icons",async()=>{
  const edit=vi.fn();vi.mocked(api.runTask).mockResolvedValue();vi.mocked(api.enableTask).mockResolvedValue();
  await act(async()=>root.render(<TaskDetails task={{...task,last_run:run}} onEdit={edit} onChange={vi.fn()} onOpenConversation={vi.fn()}/>));
  for(const label of ["Edit task","Run now","Pause"]){
    const button=host.querySelector<HTMLButtonElement>(`.topbar button[aria-label="${label}"]`)!;
    expect(button.textContent).toBe("");expect(button.querySelector("svg")).not.toBeNull();expect(button.title).not.toBe("");
    await act(async()=>button.click());
  }
  expect(edit).toHaveBeenCalled();expect(api.runTask).toHaveBeenCalledWith(task.id);expect(api.enableTask).toHaveBeenCalledWith(task.id,false);
  expect(host.querySelector('.topbar [aria-label="Completed"]')).not.toBeNull();
  expect(host.querySelector('.task-run-status [aria-label="Completed"]')).not.toBeNull();
});
it("marks a completed unread result as seen without editing its task",async()=>{
  const changed=vi.fn();
  await act(async()=>root.render(<TaskDetails task={{...task,last_run:run,unread:true}} onEdit={vi.fn()} onChange={changed} onOpenConversation={vi.fn()}/>));
  expect(api.markTaskRead).toHaveBeenCalledWith(task.id,run.id);
  expect(changed).toHaveBeenCalled();
});
it("removes the activity indicator immediately when the task finishes",async()=>{
  const active={...run,status:"running" as const,finished_at:null};
  vi.mocked(api.taskRuns).mockResolvedValue([active]);
  const props={onEdit:vi.fn(),onChange:vi.fn(),onOpenConversation:vi.fn()};
  await act(async()=>root.render(<TaskDetails task={{...task,last_run:active}} {...props}/>));
  expect(host.querySelector(".generation-activity")).not.toBeNull();
  const history=deferred<typeof run[]>();vi.mocked(api.taskRuns).mockReturnValueOnce(history.promise);
  await act(async()=>root.render(<TaskDetails task={{...task,last_run:run}} {...props}/>));
  expect(host.querySelector(".generation-activity")).toBeNull();
  await act(async()=>history.resolve([run]));
});
it("does not render the monitoring control marker as a report",async()=>{
  const unchanged={...run,status:"unchanged" as const};vi.mocked(api.taskRuns).mockResolvedValue([unchanged]);
  vi.mocked(api.load).mockResolvedValue({...conversationFixture("first"),messages:[]});
  vi.mocked(api.taskProgress).mockResolvedValue({run_id:run.id,content:"CHATMARK_NO_CHANGE",reasoning:"",tools:[],started_at:run.started_at,updated_at:run.started_at});
  await act(async()=>root.render(<TaskDetails task={{...task,last_run:unchanged}} onEdit={vi.fn()} onChange={vi.fn()} onOpenConversation={vi.fn()}/>));
  expect(host.textContent).toContain("No significant changes");expect(host.textContent).not.toContain("CHATMARK_NO_CHANGE");
  expect(api.markTaskRead).not.toHaveBeenCalled();
});
it("shows the exact run result and opens the destination only on request",async()=>{
  const open=vi.fn();await act(async()=>root.render(<TaskDetails task={task} onEdit={vi.fn()} onChange={vi.fn()} onOpenConversation={open}/>));
  expect(api.taskRuns).toHaveBeenCalledWith(task.id);
  expect(host.querySelector(".markdown")?.textContent).toBe("Only this task's result");
  expect(open).not.toHaveBeenCalled();
  await act(async()=>host.querySelector<HTMLButtonElement>(".task-status button")!.click());
  expect(open).toHaveBeenCalledWith("first");
});
it("does not apply a stale history after switching to a different task",async()=>{
  const old=deferred<ReturnType<typeof conversationFixture>>();vi.mocked(api.load).mockReturnValueOnce(old.promise);
  const props={onEdit:vi.fn(),onChange:vi.fn(),onOpenConversation:vi.fn()};
  await act(async()=>root.render(<TaskDetails task={task} {...props}/>));
  await act(async()=>root.render(<TaskDetails task={{...task,id:"task-two"}} {...props}/>));
  await act(async()=>old.resolve(conversationFixture("stale","Old conversation")));
  expect(host.textContent).not.toContain("Old conversation");
});

it("shows the saved cost of the selected scheduled result",async()=>{
  const chat=conversationFixture("first");
  vi.mocked(api.load).mockResolvedValue({...chat,messages:[{...chat.messages[0],id:`task-${task.id}-${run.id}-assistant`,role:"assistant",content:"Completed report",cost:0}]});
  await act(async()=>root.render(<TaskDetails task={{...task,last_run:run}} onEdit={vi.fn()} onChange={vi.fn()} onOpenConversation={vi.fn()}/>));
  expect(host.querySelector(".generation-cost")?.textContent).toBe("$0.000");
});

it("shows unavailable task history as an error instead of an empty history",async()=>{
  const error="Cannot read task history: invalid JSON";
  await act(async()=>root.render(<TaskDetails task={{...task,error}} onEdit={vi.fn()} onChange={vi.fn()} onOpenConversation={vi.fn()}/>));
  expect(host.querySelector('[role="alert"]')?.textContent).toBe(error);
  expect(host.textContent).not.toContain("No runs yet.");
  expect(api.taskRuns).not.toHaveBeenCalled();
  expect(host.querySelector<HTMLButtonElement>('[aria-label="Run now"]')!.disabled).toBe(true);
  expect(host.querySelector<HTMLButtonElement>('[aria-label="Edit task"]')!.disabled).toBe(true);
});
