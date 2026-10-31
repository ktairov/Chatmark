// @vitest-environment jsdom
import { act, useState } from "react";
import { createRoot, type Root } from "react-dom/client";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import { TaskExecutionSettings } from "./TaskExecutionSettings";
import { api, type ScheduledTask, type ThinkingOptions } from "./api";
import { settingsFixture, deferred } from "./test/fixtures";

vi.mock("./api",()=>({api:{modelThinkingOptions:vi.fn()}}));
const task:ScheduledTask={id:"one",name:"Task",conversation_id:"first",prompt:"Research",provider_id:"ollama",model:"old-model",thinking_mode:"auto",skill_ids:[],files_enabled:false,web_enabled:false,enabled:false,schedule:{frequency:"daily",time:"09:00",days:[]},created_at:"",updated_at:""};
const settings={...settingsFixture,providers:[{...settingsFixture.providers[0],models:["old-model","new-model"],model_names:{"new-model":"Readable model"}}]};
const changed=vi.fn();const ready=vi.fn();
function Harness(){const [value,setValue]=useState(task);return <TaskExecutionSettings task={value} settings={settings} skills={[{id:"research",name:"Research",description:"Search",content:""}]} busy={false} onReady={ready} onChange={value=>{setValue(value);changed(value);}}/>;}
let host:HTMLDivElement;let root:Root;
beforeEach(()=>{vi.resetAllMocks();Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});host=document.createElement("div");document.body.append(host);root=createRoot(host);vi.mocked(api.modelThinkingOptions).mockResolvedValue({modes:["auto","off","on"],status:"verified"});});
afterEach(async()=>{await act(async()=>root.unmount());host.remove();});
async function choose(label:string,value:string){await act(async()=>{const select=host.querySelector<HTMLSelectElement>(`[aria-label="${label}"]`)!;select.value=value;select.dispatchEvent(new Event("change",{bubbles:true}));});}
it("offers ChatGPT Plan for scheduled execution with supported thinking and tools",async()=>{
  vi.mocked(api.modelThinkingOptions).mockResolvedValue({modes:["auto","low","medium","high","xhigh","max"],status:"verified"});
  const provider={...settings.providers[0],id:"chatgpt",kind:"chatgpt" as const,name:"ChatGPT Plan",models:["account-model"]};
  await act(async()=>root.render(<TaskExecutionSettings task={{...task,provider_id:"chatgpt",model:"account-model"}} settings={{...settings,providers:[...settings.providers,provider]}} skills={[]} busy={false} onChange={changed} onReady={ready}/>));
  expect(ready).toHaveBeenLastCalledWith(true);
  expect(host.querySelector('[role="alert"]')).toBeNull();
  const options=[...host.querySelectorAll<HTMLOptionElement>('[aria-label="Task model"] option')];
  expect(options.some(option=>option.value===JSON.stringify(["chatgpt","account-model"])&&!option.disabled)).toBe(true);
  expect([...host.querySelectorAll<HTMLOptionElement>('[aria-label="Task thinking mode"] option')].map(option=>option.value)).toEqual(["auto","low","medium","high","xhigh","max"]);
  expect(host.querySelector<HTMLOptionElement>('[aria-label="Task thinking mode"] option[value="xhigh"]')?.textContent).toBe("xHigh");
  await choose("Task thinking mode","xhigh");
  expect(changed).toHaveBeenLastCalledWith(expect.objectContaining({thinking_mode:"xhigh"}));
  await choose("Task thinking mode","high");
  expect(changed).toHaveBeenLastCalledWith(expect.objectContaining({thinking_mode:"high"}));
  await act(async()=>host.querySelector<HTMLInputElement>('input[type="checkbox"]')!.click());
  expect(changed).toHaveBeenLastCalledWith(expect.objectContaining({files_enabled:true,web_enabled:true}));
});
it("edits model, supported thinking, skills and unified tools without modifying app settings",async()=>{
  await act(async()=>root.render(<Harness/>));
  expect(host.textContent).toContain("Readable model");
  await choose("Task model",JSON.stringify(["ollama","new-model"]));
  expect(api.modelThinkingOptions).toHaveBeenLastCalledWith("ollama","new-model");
  await choose("Task thinking mode","off");
  for(const checkbox of host.querySelectorAll<HTMLInputElement>('input[type="checkbox"]'))await act(async()=>checkbox.click());
  expect(changed).toHaveBeenLastCalledWith(expect.objectContaining({model:"new-model",thinking_mode:"off",skill_ids:["research"],files_enabled:true,web_enabled:true}));
  expect(host.textContent).toContain("Web search is unavailable");
  expect(settings.default_model).toBe("old-model");
});
it("ignores stale capabilities and prevents saving until the selected model is checked",async()=>{
  const old=deferred<ThinkingOptions>();vi.mocked(api.modelThinkingOptions).mockReturnValueOnce(old.promise).mockResolvedValueOnce({modes:["auto","high"],status:"verified"});
  await act(async()=>root.render(<Harness/>));
  expect(ready).toHaveBeenLastCalledWith(false);
  await choose("Task model",JSON.stringify(["ollama","new-model"]));
  await act(async()=>old.resolve({modes:["auto","off"],status:"verified"}));
  const values=[...host.querySelectorAll<HTMLOptionElement>('[aria-label="Task thinking mode"] option')].map(option=>option.value);
  expect(values).toEqual(["auto","high"]);
  expect(ready).toHaveBeenLastCalledWith(true);
});
