// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import { TaskDetails } from "./TaskDetails";
import { api, type TaskView } from "./api";
import { conversationFixture, deferred } from "./test/fixtures";

vi.mock("./api",()=>({api:{taskRuns:vi.fn(),load:vi.fn(),runTask:vi.fn(),enableTask:vi.fn()}}));
vi.mock("./MarkdownContent",()=>({MarkdownContent:({children}:{children:string})=><div className="markdown">{children}</div>}));
const task:TaskView={id:"task-one",name:"Daily research",conversation_id:"first",prompt:"Find new research",provider_id:"local",model:"test",thinking_mode:"auto",skill_ids:[],files_enabled:true,web_enabled:true,enabled:true,schedule:{frequency:"daily",time:"09:00",days:[]},created_at:"",updated_at:"",next_run:null,last_run:null,scheduler_registered:true};
const run={id:"run-one",started_at:"2026-10-10T09:00:00Z",finished_at:"2026-10-10T09:01:00Z",status:"completed" as const,error:null};
let host:HTMLDivElement;let root:Root;
beforeEach(()=>{vi.resetAllMocks();Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});host=document.createElement("div");document.body.append(host);root=createRoot(host);vi.mocked(api.taskRuns).mockResolvedValue([run]);vi.mocked(api.load).mockResolvedValue({...conversationFixture("first"),messages:[{...conversationFixture("first").messages[0],id:`task-${task.id}-${run.id}-assistant`,role:"assistant",content:"Only this task's result"}]});});
afterEach(async()=>{await act(async()=>root.unmount());host.remove();});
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
