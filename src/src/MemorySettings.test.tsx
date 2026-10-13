// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { MemorySettings } from "./MemorySettings";
import { api, type MemoryEntry } from "./api";
import { conversationFixture, deferred } from "./test/fixtures";

vi.mock("./api",()=>({api:{memory:vi.fn(),updateMemory:vi.fn(),deleteMemory:vi.fn(),openMemoryFolder:vi.fn()}}));
vi.mock("./MarkdownContent",()=>({MarkdownContent:({children}:{children:string})=><div className="markdown">{children}</div>}));
const entry:MemoryEntry={id:"memory",title:"Database decision",content:"Use PostgreSQL for Lantern.",tags:["architecture"],scope:"workspace",conversation_id:null,source:{conversation_id:"first",message_id:"source-message"},created_at:"2026-10-13T09:00:00Z",updated_at:"2026-10-13T10:00:00Z",revision:"original-revision"};
let root:Root;let host:HTMLDivElement;
beforeEach(()=>{
  vi.resetAllMocks();Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});
  host=document.createElement("div");document.body.append(host);root=createRoot(host);
  vi.mocked(api.memory).mockResolvedValue([entry]);vi.mocked(api.openMemoryFolder).mockResolvedValue();
});
afterEach(async()=>{await act(async()=>root.unmount());host.remove();vi.unstubAllGlobals()});
async function mount(onOpenSource=vi.fn()) {await act(async()=>root.render(<MemorySettings workspaceRoot="/workspace" conversations={[conversationFixture("first","Architecture discussion")]} onOpenSource={onOpenSource}/>));return onOpenSource}
async function click(text:string){await act(async()=>[...host.querySelectorAll<HTMLButtonElement>("button")].find(button=>button.textContent===text)!.click())}
async function type(label:string,value:string){await act(async()=>{
  const input=host.querySelector<HTMLInputElement|HTMLTextAreaElement>(`[aria-label="${label}"]`)!;
  const prototype=input instanceof HTMLTextAreaElement?HTMLTextAreaElement.prototype:HTMLInputElement.prototype;
  Object.getOwnPropertyDescriptor(prototype,"value")!.set!.call(input,value);input.dispatchEvent(new Event("input",{bubbles:true}));
})}

it("shows plaintext policy, metadata and a navigable source",async()=>{
  const open=await mount();
  expect(api.memory).toHaveBeenCalledWith("/workspace");
  expect(host.textContent).toContain("Memory is stored unencrypted");
  expect(host.textContent).toContain(entry.content);
  await click("Architecture discussion");expect(open).toHaveBeenCalledWith("first","source-message");
  await click("Open in Finder");expect(api.openMemoryFolder).toHaveBeenCalledWith("/workspace");
});
it("filters by text, tags and scope without invoking model tools",async()=>{
  vi.mocked(api.memory).mockResolvedValue([entry,{...entry,id:"private",title:"Private preference",scope:"conversation",conversation_id:"first",content:"Prefer detailed reports",tags:["writing"]}]);
  await mount();
  await type("Search memory","writing");
  expect(host.querySelector(".memory-list")?.textContent).toContain("Private preference");expect(host.querySelector(".memory-list")?.textContent).not.toContain("Database decision");
  await type("Search memory","");
  await act(async()=>{const select=host.querySelector<HTMLSelectElement>('[aria-label="Memory scope"]')!;select.value="workspace";select.dispatchEvent(new Event("change",{bubbles:true}))});
  expect(host.querySelector(".memory-list")?.textContent).not.toContain("Private preference");
});
it("updates using the read revision, clears tags and preserves the source",async()=>{
  vi.mocked(api.updateMemory).mockImplementation(async(_,value)=>({...value,revision:"new-revision"}));
  await mount();await click("Edit");await type("Memory content","Use SQLite for Lantern.");await type("Memory tags","");await click("Save memory");
  expect(api.updateMemory).toHaveBeenCalledWith("/workspace",expect.objectContaining({id:"memory",revision:"original-revision",content:"Use SQLite for Lantern.",tags:[],source:entry.source}));
  expect(host.querySelector('[aria-label="Memory content"]')).toBeNull();expect(host.textContent).toContain("Use SQLite for Lantern.");
});
it("preserves unsaved edits on a conflict and does not overwrite them on focus",async()=>{
  vi.mocked(api.updateMemory).mockRejectedValue(new Error("Memory changed. Read it again."));
  await mount();await click("Edit");await type("Memory content","Unsaved decision");await click("Save memory");
  expect(host.querySelector('[role="alert"]')?.textContent).toContain("Your edits are preserved");
  expect(host.querySelector<HTMLTextAreaElement>('[aria-label="Memory content"]')?.value).toBe("Unsaved decision");
  await act(async()=>window.dispatchEvent(new Event("focus")));expect(api.memory).toHaveBeenCalledTimes(1);
  await click("Cancel edit");await click("Refresh");expect(api.memory).toHaveBeenCalledTimes(2);
});
it("requires confirmation and uses the revision when deleting only a memory",async()=>{
  const confirm=vi.fn().mockReturnValue(false);vi.stubGlobal("confirm",confirm);vi.mocked(api.deleteMemory).mockResolvedValue();
  await mount();await click("Delete memory");expect(api.deleteMemory).not.toHaveBeenCalled();
  confirm.mockReturnValue(true);await click("Delete memory");
  expect(api.deleteMemory).toHaveBeenCalledWith("/workspace","memory","original-revision");expect(host.textContent).not.toContain(entry.content);
});
it("shows unavailable sources and retains the saved memory",async()=>{
  await act(async()=>root.render(<MemorySettings workspaceRoot="/workspace"/>));
  expect(host.textContent).toContain("Source conversation unavailable");expect(host.textContent).toContain(entry.content);
});
it("does not apply a late response from a previous workspace",async()=>{
  const pending=deferred<MemoryEntry[]>();vi.mocked(api.memory).mockReturnValueOnce(pending.promise).mockResolvedValueOnce([{...entry,title:"New workspace decision"}]);
  await act(async()=>root.render(<MemorySettings key="one" workspaceRoot="/one"/>));
  await act(async()=>root.render(<MemorySettings key="two" workspaceRoot="/two"/>));
  await act(async()=>pending.resolve([entry]));
  expect(host.textContent).toContain("New workspace decision");expect(host.textContent).not.toContain("Database decision");
});
it("reports storage failures without hiding them as an empty memory store",async()=>{
  vi.mocked(api.memory).mockRejectedValue(new Error("Invalid memory metadata"));await mount();
  expect(host.querySelector('[role="alert"]')?.textContent).toContain("Invalid memory metadata");
});
