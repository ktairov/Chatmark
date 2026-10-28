// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import { TaskDialog, TaskList } from "./ScheduledTasks";
import { api, type ScheduledTask, type TaskView } from "./api";
import { settingsFixture as baseSettings, conversationFixture } from "./test/fixtures";
vi.mock("./api",()=>({api:{saveTask:vi.fn(),runTask:vi.fn(),enableTask:vi.fn(),deleteTask:vi.fn(),modelThinkingOptions:vi.fn()}}));
const settingsFixture={...baseSettings,providers:[{...baseSettings.providers[0],id:"local",models:["test-model"],default_model:"test-model"}]};
const task:ScheduledTask={id:"00000000-0000-4000-8000-000000000001",name:"Daily research",conversation_id:"first",prompt:"Find the latest research",provider_id:"local",model:"test-model",thinking_mode:"auto",skill_ids:[],files_enabled:true,web_enabled:false,enabled:true,schedule:{frequency:"daily",time:"09:00",days:[1]},created_at:"",updated_at:""};
let host:HTMLDivElement;let root:Root;
beforeEach(()=>{vi.resetAllMocks();Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});host=document.createElement("div");document.body.append(host);root=createRoot(host);vi.mocked(api.saveTask).mockResolvedValue();vi.mocked(api.runTask).mockResolvedValue();vi.mocked(api.enableTask).mockResolvedValue();vi.mocked(api.modelThinkingOptions).mockResolvedValue({modes:["auto","off"],status:"verified"})});
afterEach(async()=>{await act(async()=>root.unmount());host.remove()});
it("offers a one-minute interval and saves custom minute intervals",async()=>{
  await act(async()=>root.render(<TaskDialog initial={task} settings={settingsFixture} onSaved={vi.fn()} onClose={vi.fn()}/>));
  const repeat=host.querySelector<HTMLSelectElement>('[aria-label="Repeat"]')!;
  await act(async()=>{repeat.value="interval";repeat.dispatchEvent(new Event("change",{bubbles:true}));});
  const input=host.querySelector<HTMLInputElement>('[aria-label="Interval (minutes)"]')!;
  expect(input.value).toBe("1");expect(input.min).toBe("1");expect(host.querySelector('input[type="time"]')).toBeNull();
  await act(async()=>host.querySelector("form")!.dispatchEvent(new Event("submit",{bubbles:true,cancelable:true})));
  expect(api.saveTask).toHaveBeenLastCalledWith(expect.objectContaining({schedule:expect.objectContaining({frequency:"interval",interval_minutes:1})}));
  await act(async()=>{Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!.call(input,"5");input.dispatchEvent(new Event("input",{bubbles:true}));});
  await act(async()=>host.querySelector("form")!.dispatchEvent(new Event("submit",{bubbles:true,cancelable:true})));
  expect(api.saveTask).toHaveBeenLastCalledWith(expect.objectContaining({schedule:expect.objectContaining({frequency:"interval",interval_minutes:5})}));
});
it("rejects empty, sub-minute, fractional and oversized intervals before saving",async()=>{
  await act(async()=>root.render(<TaskDialog initial={{...task,schedule:{...task.schedule,frequency:"interval",interval_minutes:1}}} settings={settingsFixture} onSaved={vi.fn()} onClose={vi.fn()}/>));
  const input=host.querySelector<HTMLInputElement>('[aria-label="Interval (minutes)"]')!;
  for(const value of ["","0","-1","1.5","525601"]){
    await act(async()=>{Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!.call(input,value);input.dispatchEvent(new Event("input",{bubbles:true}));});
    expect(host.querySelector<HTMLButtonElement>('button[type="submit"]')!.disabled).toBe(true);
    await act(async()=>host.querySelector("form")!.dispatchEvent(new Event("submit",{bubbles:true,cancelable:true})));
  }
  expect(api.saveTask).not.toHaveBeenCalled();
});
it("preselects and saves skills inherited by a new scheduled task",async()=>{
  const inherited={...task,skill_ids:["research"]};
  await act(async()=>root.render(<TaskDialog initial={inherited} settings={settingsFixture} skills={[{id:"research",name:"Web Research",description:"Search and verify sources",content:""}]} onSaved={vi.fn()} onClose={vi.fn()}/>));
  expect(host.querySelector<HTMLInputElement>(".task-skill-choices input")?.checked).toBe(true);
  await act(async()=>host.querySelector("form")!.dispatchEvent(new Event("submit",{bubbles:true,cancelable:true})));
  expect(api.saveTask).toHaveBeenCalledWith(expect.objectContaining({skill_ids:["research"]}));
});
it("adds explicit task context and can disable original discussion and result carry-over",async()=>{
  const source=conversationFixture("source","Research notes");
  await act(async()=>root.render(<TaskDialog initial={task} settings={settingsFixture} conversations={[source]} onSaved={vi.fn()} onClose={vi.fn()}/>));
  const input=host.querySelector<HTMLTextAreaElement>('[placeholder="Type @ to choose context"]')!;
  await act(async()=>{Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"@");input.dispatchEvent(new Event("input",{bubbles:true}));});
  await act(async()=>host.querySelector<HTMLButtonElement>(".reference-picker-row button")!.click());
  for(const label of host.querySelectorAll<HTMLLabelElement>(".task-context .task-checkbox")){
    await act(async()=>label.querySelector<HTMLInputElement>("input")!.click());
  }
  await act(async()=>host.querySelector("form")!.dispatchEvent(new Event("submit",{bubbles:true,cancelable:true})));
  expect(api.saveTask).toHaveBeenCalledWith(expect.objectContaining({source_message_ids:[],include_last_result:false,context_references:[expect.objectContaining({kind:"conversation",path:"source",name:"Research notes"})]}));
});
it("saves a calendar task with independently editable execution settings",async()=>{const saved=vi.fn();await act(async()=>root.render(<TaskDialog initial={task} settings={settingsFixture} onSaved={saved} onClose={vi.fn()}/>));expect(host.textContent).toContain("Settings belong to this task");await act(async()=>host.querySelector("form")!.dispatchEvent(new Event("submit",{bubbles:true,cancelable:true})));expect(api.saveTask).toHaveBeenCalledWith({...task,web_enabled:true});expect(saved).toHaveBeenCalledOnce()});
it("keeps registration errors in the dialog",async()=>{vi.mocked(api.saveTask).mockRejectedValue("Calendar registration failed");const saved=vi.fn();await act(async()=>root.render(<TaskDialog initial={task} settings={settingsFixture} onSaved={saved} onClose={vi.fn()}/>));await act(async()=>host.querySelector("form")!.dispatchEvent(new Event("submit",{bubbles:true,cancelable:true})));expect(host.querySelector('[role="alert"]')?.textContent).toContain("Calendar registration failed");expect(saved).not.toHaveBeenCalled()});
it("selects the task itself and exposes run and pause actions",async()=>{const view:TaskView={...task,next_run:"2026-10-10T09:00:00+03:00",last_run:null,scheduler_registered:true};const select=vi.fn();const changed=vi.fn();await act(async()=>root.render(<TaskList tasks={[view]} activeId="" onSelect={select} onEdit={vi.fn()} onChange={changed} onError={vi.fn()}/>));await act(async()=>host.querySelector<HTMLButtonElement>(".task-select")!.click());expect(select).toHaveBeenCalledWith(task.id);await act(async()=>host.querySelector<HTMLButtonElement>('[aria-haspopup="menu"]')!.click());await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')].find(button=>button.textContent==="Run now")!.click());expect(api.runTask).toHaveBeenCalledWith(task.id);await act(async()=>host.querySelector<HTMLButtonElement>('[aria-haspopup="menu"]')!.click());await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')].find(button=>button.textContent==="Pause")!.click());expect(api.enableTask).toHaveBeenCalledWith(task.id,false);expect(changed).toHaveBeenCalledTimes(2)});
it("shows running tasks and prevents destructive changes during a run",async()=>{const view:TaskView={...task,next_run:null,last_run:{id:"run",started_at:"2026-10-09T09:00:00Z",finished_at:null,status:"running",error:null},scheduler_registered:true};await act(async()=>root.render(<TaskList tasks={[view]} activeId="first" onSelect={vi.fn()} onEdit={vi.fn()} onChange={vi.fn()} onError={vi.fn()}/>));expect(host.querySelector('[aria-label="Task running"]')).not.toBeNull();await act(async()=>host.querySelector<HTMLButtonElement>('[aria-haspopup="menu"]')!.click());expect([...host.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')].find(button=>button.textContent==="Delete task…")!.disabled).toBe(true)});
