// @vitest-environment jsdom
import { act, useRef, useState } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { SkillPicker } from "./SkillPicker";
import { ReferencePicker } from "./ReferencePicker";
import { api, type Skill } from "./api";
import { conversationFixture } from "./test/fixtures";

vi.mock("./api",()=>({api:{load:vi.fn()}}));
const skills:Skill[]=[{id:"alpha",name:"Alpha",description:"First skill",content:""},{id:"beta",name:"Beta",description:"Second skill",content:""},{id:"gamma",name:"Gamma",description:"Third skill",content:""}];
const first=conversationFixture("first");const second=conversationFixture("second");
const addSkill=vi.fn();const addReference=vi.fn();
let host:HTMLDivElement;let root:Root;
function Harness({kind,initial}:{kind:"skills"|"references";initial:string}) {
  const [text,setText]=useState(initial);const inputRef=useRef<HTMLTextAreaElement>(null);
  return <div className="composer"><textarea ref={inputRef} value={text} onChange={event=>setText(event.target.value)}/>{kind==="skills"?<SkillPicker skills={skills} permanent={[]} once={[]} text={text} onTextChange={setText} onAdd={addSkill} inputRef={inputRef}/>:<ReferencePicker items={[first,second]} currentId="current" text={text} onTextChange={setText} onAdd={addReference} inputRef={inputRef}/>}</div>;
}
beforeEach(()=>{vi.resetAllMocks();Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});host=document.createElement("div");document.body.append(host);root=createRoot(host);vi.mocked(api.load).mockResolvedValue(second)});
afterEach(async()=>{await act(async()=>root.unmount());host.remove()});
async function key(key:string,target:Element=host.querySelector("textarea")!,extra:KeyboardEventInit={}) {const event=new KeyboardEvent("keydown",{key,bubbles:true,cancelable:true,...extra});await act(async()=>target.dispatchEvent(event));return event;}
async function type(target:HTMLInputElement|HTMLTextAreaElement,value:string) {await act(async()=>{Object.getOwnPropertyDescriptor(target instanceof HTMLTextAreaElement?HTMLTextAreaElement.prototype:HTMLInputElement.prototype,"value")!.set!.call(target,value);target.dispatchEvent(new Event("input",{bubbles:true}))});}
it("navigates slash skills and selects the highlighted item with Enter",async()=>{
  await act(async()=>root.render(<Harness kind="skills" initial="/"/>));
  await key("ArrowDown");
  expect(host.querySelector('[data-highlighted="true"]')?.textContent).toContain("Beta");
  await key("Enter");
  expect(addSkill).toHaveBeenCalledExactlyOnceWith("beta");
  expect(host.querySelector<HTMLTextAreaElement>("textarea")!.value).toBe("");
  expect(host.querySelector('[role="listbox"]')).toBeNull();
  expect(document.activeElement).toBe(host.querySelector("textarea"));
});
it("dismisses both button and slash pickers on outside click and reopens after editing the query",async()=>{
  await act(async()=>root.render(<Harness kind="skills" initial=""/>));
  await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Skills"]')!.click());
  expect(host.querySelector('[role="listbox"]')).not.toBeNull();
  await act(async()=>document.body.dispatchEvent(new Event("pointerdown",{bubbles:true})));
  expect(host.querySelector('[role="listbox"]')).toBeNull();
  const input=host.querySelector<HTMLTextAreaElement>("textarea")!;
  await type(input,"/al");
  expect(host.querySelector('[role="listbox"]')?.textContent).toContain("Alpha");
  await act(async()=>document.body.dispatchEvent(new Event("pointerdown",{bubbles:true})));
  expect(host.querySelector('[role="listbox"]')).toBeNull();
  await type(input,"/alp");
  await key("Enter");
  expect(addSkill).toHaveBeenCalledExactlyOnceWith("alpha");
});
it("reopens the slash picker after each selection, including the same shortcut text",async()=>{
  await act(async()=>root.render(<Harness kind="skills" initial="/"/>));
  const input=host.querySelector<HTMLTextAreaElement>("textarea")!;
  for(const id of ["alpha","beta","gamma"]){
    expect(host.querySelector('[role="listbox"]')).not.toBeNull();
    const index=skills.findIndex(skill=>skill.id===id);
    for(let step=0;step<index;step++)await key("ArrowDown");
    await key("Enter");
    expect(addSkill).toHaveBeenLastCalledWith(id);
    expect(input.value).toBe("");
    expect(host.querySelector('[role="listbox"]')).toBeNull();
    await type(input,"/");
  }
  expect(addSkill).toHaveBeenCalledTimes(3);
});
it("reopens a slash shortcut after dismissing and deleting it",async()=>{
  await act(async()=>root.render(<Harness kind="skills" initial="/"/>));
  await key("Escape");
  expect(host.querySelector('[role="listbox"]')).toBeNull();
  const input=host.querySelector<HTMLTextAreaElement>("textarea")!;
  await type(input,"");await type(input,"/");
  expect(host.querySelector('[role="listbox"]')).not.toBeNull();
  await key("Enter");expect(addSkill).toHaveBeenCalledExactlyOnceWith("alpha");
});
it("navigates the skill search field, wraps upward, and resets after filtering",async()=>{
  await act(async()=>root.render(<Harness kind="skills" initial=""/>));
  await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Skills"]')!.click());
  const input=host.querySelector<HTMLInputElement>("input")!;
  await key("ArrowUp",input);
  expect(host.querySelector('[data-highlighted="true"]')?.textContent).toContain("Gamma");
  await type(input,"Beta");
  expect(host.querySelector('[data-highlighted="true"]')?.textContent).toContain("Beta");
  await key("Enter",input);expect(addSkill).toHaveBeenCalledExactlyOnceWith("beta");
});
it("does not select skills after Escape, with modifier keys, or with no results",async()=>{
  await act(async()=>root.render(<Harness kind="skills" initial="/"/>));
  await key("Enter",undefined,{isComposing:true});expect(addSkill).not.toHaveBeenCalled();
  await key("Enter",undefined,{ctrlKey:true});expect(addSkill).not.toHaveBeenCalled();
  await key("Escape");await key("Enter");expect(addSkill).not.toHaveBeenCalled();
  const input=host.querySelector<HTMLTextAreaElement>("textarea")!;
  await type(input,"/missing");await key("ArrowDown");await key("ArrowUp");await key("Enter");expect(addSkill).not.toHaveBeenCalled();
});
it("navigates conversation references and confirms the highlighted conversation",async()=>{
  await act(async()=>root.render(<Harness kind="references" initial="@"/>));
  await key("ArrowDown");
  expect(host.querySelector('[aria-selected="true"]')?.textContent).toContain(second.title);
  await key("Enter");expect(addReference).toHaveBeenCalledExactlyOnceWith(second,undefined);
});
it("opens message references with Right and selects a message with Down and Enter",async()=>{
  await act(async()=>root.render(<Harness kind="references" initial="@"/>));
  await key("ArrowDown");await key("ArrowRight");expect(api.load).toHaveBeenCalledExactlyOnceWith("second");
  await key("ArrowDown");expect(host.querySelector('[aria-selected="true"]')?.classList.contains("reference-picker-message")).toBe(true);
  await key("Enter");expect(addReference).toHaveBeenCalledExactlyOnceWith(second,second.messages[0]);
});
it("collapses references with Left and resets selection when the query changes",async()=>{
  await act(async()=>root.render(<Harness kind="references" initial="@"/>));
  await key("ArrowDown");await key("ArrowRight");await key("ArrowDown");await key("ArrowLeft");
  expect(host.querySelector(".reference-picker-message")).toBeNull();
  await type(host.querySelector<HTMLTextAreaElement>("textarea")!,`@${first.title}`);
  await key("Enter");expect(addReference).toHaveBeenCalledExactlyOnceWith(first,undefined);
});
