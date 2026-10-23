// @vitest-environment jsdom
import { act, Profiler } from "react";
import * as markdownModule from "react-markdown";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { api } from "./api";
import {
  conversationFixture,
  deferred,
  settingsFixture,
} from "./test/fixtures";
import type { Conversation, ConversationMeta } from "./model";
import type { ModelCatalog, ToolActivity } from "./api";

const menuHarness=vi.hoisted(()=>({handler:null as ((action:string)=>void)|null}));
const generationHarness=vi.hoisted(()=>({handler:null as ((event:{conversation_id:string;kind:"content"|"content-reset"|"reasoning"|"reasoning-reset"|"status";delta:string})=>void)|null}));
const toolHarness=vi.hoisted(()=>({handler:null as ((event:ToolActivity)=>void)|null}));

vi.mock("react-markdown", async importOriginal => {
  const actual = await importOriginal<typeof import("react-markdown")>();
  return import.meta.env.VITE_PROFILE_STREAMING ? { ...actual, default: vi.fn(actual.default) } : actual;
});

vi.mock("./api", () => ({
  api: {
    updateMenu: vi.fn(),
    openWorkspaceInstructions: vi.fn(),
    resolveConversationPath: vi.fn(),
    memory: vi.fn(),
    updateMemory: vi.fn(),
    deleteMemory: vi.fn(),
    openMemoryFolder: vi.fn(),
    stopTask: vi.fn(),
    taskRuns: vi.fn(),
    taskProgress: vi.fn(),
    markTaskRead: vi.fn(),
    tasks: vi.fn(),
    saveTask: vi.fn(),
    runTask: vi.fn(),
    enableTask: vi.fn(),
    deleteTask: vi.fn(),
    settings: vi.fn(),
    skills: vi.fn(),
    defaultSkills: vi.fn(),
    setDefaultSkills: vi.fn(),
    openSkillsFolder: vi.fn(),
    list: vi.fn(),
    folders: vi.fn(),
    createFolder: vi.fn(),
    load: vi.fn(),
    search: vi.fn(),
    refreshOllamaModels: vi.fn(),
    providerModels: vi.fn(),
    modelContext: vi.fn(),
    modelThinkingOptions: vi.fn(),
    deleteTag: vi.fn(),
    saveSettings: vi.fn(),
    setDefaultModel: vi.fn(),
    create: vi.fn(),
    fork: vi.fn(),
    switchWorkspace: vi.fn(),
    createWorkspace: vi.fn(),
    forgetWorkspace: vi.fn(),
    showWorkspace: vi.fn(),
    workspaceStatus: vi.fn(),
    chooseWorkspace: vi.fn(),
    save: vi.fn(),
    append: vi.fn(),
    attach: vi.fn(),
    attachImage: vi.fn(),
    readImageAttachment: vi.fn(),
    chooseAttachment: vi.fn(),
    generate: vi.fn(),
    compact: vi.fn(),
    encrypt: vi.fn(),
    unlock: vi.fn(),
    lock: vi.fn(),
    continueReply: vi.fn(),
    stop: vi.fn(),
    pinConversation: vi.fn(),
    archive: vi.fn(),
    delete: vi.fn(),
    chooseExportFolder: vi.fn(),
    exportConversation: vi.fn(),
  },
  events: {
    menu: async (handler:(action:string)=>void) => {menuHarness.handler=handler;return()=>{if(menuHarness.handler===handler)menuHarness.handler=null}},
    closeRequested: async () => () => {},
    exitRequested: async () => () => {},
    generationChunk: async (handler:(event:{conversation_id:string;kind:"content"|"content-reset"|"reasoning"|"reasoning-reset"|"status";delta:string})=>void) => {generationHarness.handler=handler;return()=>{if(generationHarness.handler===handler)generationHarness.handler=null}},
    toolActivity: async (handler:(event:ToolActivity)=>void) => {toolHarness.handler=handler;return()=>{if(toolHarness.handler===handler)toolHarness.handler=null}},
  },
}));

let host: HTMLDivElement;
let root: Root;
const first = conversationFixture("first", "First conversation");
const second = conversationFixture("second", "Second conversation");

it.skipIf(!import.meta.env.VITE_PROFILE_STREAMING)("profiles streaming with sixty completed messages", async () => {
  vi.useRealTimers();
  const history = { ...first, messages: Array.from({ length: 60 }, (_, index) => ({
    ...first.messages[0], id: `history-${index}`, content: `Profile history ${index}\n\n**Completed text** with a [link](https://example.com).`,
  })) };
  vi.mocked(api.load).mockResolvedValue(history);
  const pending = deferred<Conversation>();
  vi.mocked(api.generate).mockReturnValue(pending.promise);
  const markdown = vi.mocked(markdownModule.default);
  const durations: number[] = [];
  try {
    await act(async () => root.render(<Profiler id="stream-profile" onRender={(_id, _phase, duration) => durations.push(duration)}><App /></Profiler>));
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')]
      .find(button => button.querySelector("strong")?.textContent === "Continue reply")!.click());
    await act(async () => host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    markdown.mockClear();
    durations.length = 0;
    for (let index = 0; index < 25; index++) {
      await act(async () => generationHarness.handler?.({ conversation_id: "first", kind: "content", delta: "Live response. " }));
    }
    const staticRenders = markdown.mock.calls.filter(([props]) => props.children?.startsWith("Profile history")).length;
    expect(staticRenders).toBe(0);
    expect(host.querySelector('[data-message-id="stream"]')?.textContent).toContain("Live response.");
    console.log("STREAM_PROFILE", JSON.stringify({ messages: 60, chunks: 25, static_markdown_renders: staticRenders, commits: durations.length, actual_duration_ms: durations.reduce((sum, value) => sum + value, 0) }));
    await act(async () => pending.resolve(history));
  } finally { markdown.mockClear(); }
});

async function mount() {
  await act(async () => {
    root.render(<App />);
  });
}
async function clickConversation(title: string) {
  const row = [...host.querySelectorAll(".conversation-row")].find((row) =>
    row.textContent?.includes(title),
  );
  expect(row).toBeDefined();
  await act(async () => {
    row!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
  });
}
async function search(value: string) {
  await act(async () => {
    const input = host.querySelector<HTMLInputElement>(".search input")!;
    Object.getOwnPropertyDescriptor(
      HTMLInputElement.prototype,
      "value",
    )!.set!.call(input, value);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await act(async () => {
    vi.advanceTimersByTime(180);
  });
}
async function unlockCurrentConversation(password = "source-password") {
  await act(async()=>host.querySelector<HTMLButtonElement>(".locked-conversation button")!.click());
  const dialog=host.querySelector<HTMLElement>('[role="dialog"][aria-label="Unlock conversation"]')!;
  const input=dialog.querySelector<HTMLInputElement>('input[type="password"]')!;
  await act(async()=>{
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!.call(input,password);
    input.dispatchEvent(new Event("input",{bubbles:true}));
  });
  await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
}

beforeEach(() => {
  menuHarness.handler=null;
  generationHarness.handler=null;
  toolHarness.handler=null;
  vi.resetAllMocks();
  vi.mocked(api.updateMenu).mockResolvedValue();
  vi.mocked(api.openWorkspaceInstructions).mockResolvedValue();
  vi.mocked(api.memory).mockResolvedValue([]);
  vi.mocked(api.taskRuns).mockResolvedValue([]);
  vi.mocked(api.taskProgress).mockResolvedValue(null);
  vi.mocked(api.markTaskRead).mockResolvedValue();
  vi.useFakeTimers();
  localStorage.clear();
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  vi.mocked(api.settings).mockResolvedValue(structuredClone(settingsFixture));
  vi.mocked(api.skills).mockResolvedValue([]);
  vi.mocked(api.tasks).mockResolvedValue([]);
  vi.mocked(api.defaultSkills).mockResolvedValue([]);
  vi.mocked(api.list).mockResolvedValue([first, second]);
  vi.mocked(api.folders).mockResolvedValue([]);
  vi.mocked(api.load).mockImplementation(async (id) =>
    structuredClone(id === "second" ? second : first),
  );
  vi.mocked(api.refreshOllamaModels).mockResolvedValue([]);
  vi.mocked(api.workspaceStatus).mockResolvedValue(true);
  vi.mocked(api.modelContext).mockResolvedValue({allocated_context: null, model_limit: null});
  vi.mocked(api.modelThinkingOptions).mockResolvedValue({modes:["auto","off","low","medium","high"],status:"verified"});
  vi.mocked(api.setDefaultModel).mockImplementation(async (providerId, model, pinned) => ({
    ...settingsFixture,
    default_provider: pinned ? providerId : null,
    default_model: pinned ? model : null,
  }));
  vi.mocked(api.create).mockResolvedValue(conversationFixture("created"));
  vi.mocked(api.save).mockImplementation(async value => value);
  vi.mocked(api.generate).mockResolvedValue(structuredClone(first));
  vi.mocked(api.continueReply).mockResolvedValue(structuredClone(first));
  vi.mocked(api.stop).mockResolvedValue();
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("asynchronous application state", () => {
  it.each(["Projects/Research", ""])("uses the clicked document's folder %j for new documents and folders",async folder=>{
    const target={...second,folder};
    vi.mocked(api.list).mockResolvedValue([first,target]);
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id===target.id?target:first));
    vi.mocked(api.folders).mockResolvedValue([{path:"Elsewhere",name:"Elsewhere"},{path:"Projects",name:"Projects"},{path:"Projects/Research",name:"Research"}]);
    vi.mocked(api.createFolder).mockResolvedValue({path:folder?`${folder}/Child`:"Child",name:"Child"});
    await mount();
    if(folder) {
      for(const name of ["Projects","Research"]) {
        const row=[...host.querySelectorAll<HTMLElement>(".folder-row")].find(row=>row.querySelector("span")?.textContent===name)!;
        await act(async()=>row.querySelector<HTMLButtonElement>(".disclosure")!.click());
      }
    }
    const elsewhere=[...host.querySelectorAll<HTMLElement>(".folder-row")].find(row=>row.textContent?.includes("Elsewhere"))!;
    await act(async()=>elsewhere.click());
    await clickConversation(target.title);
    expect(host.querySelector<HTMLButtonElement>('[aria-label="New folder"]')?.title).toBe(folder?`New folder inside ${folder}`:"New folder");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="New conversation"]')!.click());
    const title=host.querySelector<HTMLInputElement>(".title-input")!;
    await act(async()=>{Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!.call(title,"New document");title.dispatchEvent(new Event("input",{bubbles:true}));});
    await act(async()=>title.dispatchEvent(new FocusEvent("focusout",{bubbles:true})));
    expect(api.create).toHaveBeenCalledWith(expect.objectContaining({folder}));
    // Select the source again so folder creation follows the document, not the new draft.
    await act(async()=>elsewhere.click());
    await clickConversation(target.title);
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="New folder"]')!.click());
    const dialog=host.querySelector<HTMLElement>('[role="dialog"][aria-label="New folder"]')!;
    await act(async()=>{const input=dialog.querySelector<HTMLInputElement>("input")!;Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!.call(input,"Child");input.dispatchEvent(new Event("input",{bubbles:true}));});
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(api.createFolder).toHaveBeenCalledWith(folder,"Child");
  });
  it("selects a locked pinned document's folder before its content can be loaded",async()=>{
    const locked={...second,folder:"Private",pinned:true,encrypted:true};
    vi.mocked(api.list).mockResolvedValue([first,locked]);
    vi.mocked(api.folders).mockResolvedValue([{path:"Private",name:"Private"}]);
    vi.mocked(api.load).mockImplementation(async id=>{if(id===locked.id)throw new Error("Locked");return structuredClone(first);});
    await mount();await clickConversation(locked.title);
    expect(host.querySelector<HTMLButtonElement>('[aria-label="New folder"]')?.title).toBe("New folder inside Private");
    expect(host.querySelector(".folder-row.selected")?.textContent).toContain("Private");
  });
  it("keeps the latest document's folder when an older load finishes later",async()=>{
    const older={...first,folder:"Older",pinned:true};const latest={...second,folder:"Latest",pinned:true};
    vi.mocked(api.list).mockResolvedValue([older,latest]);
    vi.mocked(api.folders).mockResolvedValue([{path:"Older",name:"Older"},{path:"Latest",name:"Latest"}]);
    await mount();
    const slow=deferred<Conversation>();const fast=deferred<Conversation>();
    vi.mocked(api.load).mockImplementation(id=>id===older.id?slow.promise:fast.promise);
    await clickConversation(older.title);await clickConversation(latest.title);
    expect(host.querySelector<HTMLButtonElement>('[aria-label="New folder"]')?.title).toBe("New folder inside Latest");
    await act(async()=>fast.resolve(latest));await act(async()=>slow.resolve(older));
    expect(host.querySelector<HTMLButtonElement>('[aria-label="New folder"]')?.title).toBe("New folder inside Latest");
  });
  it("shows folder creation before conversation creation in the sidebar header", async () => {
    await mount();
    const actions = [...host.querySelectorAll<HTMLButtonElement>(".brand-actions button")];
    expect(actions.map(button => button.getAttribute("aria-label"))).toEqual([
      "New folder",
      "New conversation",
    ]);
    expect(host.querySelector(".brand > button")?.getAttribute("aria-label")).toBe("Settings");
    expect(host.querySelector(".brand > div strong")?.textContent).toBe("Chatmark");
    expect(host.querySelector(".brand > div span")?.textContent).toBe("Local conversations");
    await act(async () => actions[0].click());
    expect(host.querySelector('[role="dialog"][aria-label="New folder"]')).not.toBeNull();
  });

  it("routes global menu commands to folder, context and appearance controls", async () => {
    await mount();
    await act(async()=>menuHarness.handler?.("chatmark.new-folder"));
    expect(host.querySelector('[role="dialog"][aria-label="New folder"]')).not.toBeNull();
    await act(async()=>host.querySelector<HTMLButtonElement>('[role="dialog"][aria-label="New folder"] button[type="button"]')!.click());
    await act(async()=>menuHarness.handler?.("chatmark.toggle-context"));
    expect(host.querySelector(".context-panel")).not.toBeNull();
    await act(async()=>menuHarness.handler?.("chatmark.theme.night"));
    expect(host.querySelector<HTMLElement>(".shell")!.style.colorScheme).toBe("dark");
  });

  it("synchronizes native menu labels and opens conversation controls", async () => {
    await mount();
    expect(api.updateMenu).toHaveBeenLastCalledWith(expect.objectContaining({
      items:expect.objectContaining({"chatmark.archive":{enabled:true,text:"Archive Conversation"}}),
      recent_workspaces:["/workspace/two"],
    }));
    await act(async()=>menuHarness.handler?.("chatmark.conversation.system"));
    expect(host.querySelector(".conversation-meta textarea")).not.toBeNull();
    expect(api.updateMenu).toHaveBeenLastCalledWith(expect.objectContaining({items:expect.objectContaining({"chatmark.conversation.system":{enabled:true,text:"Hide System Prompt"}})}));
    await act(async()=>menuHarness.handler?.("chatmark.conversation.rename"));
    expect(host.querySelector('[role="dialog"]')?.textContent).toContain("Rename conversation");
  });

  it("routes workspace and help commands without changing conversation data", async () => {
    vi.mocked(api.showWorkspace).mockResolvedValue();
    vi.mocked(api.openSkillsFolder).mockResolvedValue();
    await mount();
    await act(async()=>menuHarness.handler?.("chatmark.workspace.reveal"));
    expect(api.showWorkspace).toHaveBeenCalledWith("/workspace/one");
    await act(async()=>menuHarness.handler?.("chatmark.help.skills"));
    expect(api.openSkillsFolder).toHaveBeenCalledOnce();
    await act(async()=>menuHarness.handler?.("chatmark.help.instructions"));
    expect(api.openWorkspaceInstructions).toHaveBeenCalledOnce();
    await act(async()=>menuHarness.handler?.("chatmark.help.shortcuts"));
    expect(host.querySelector('[role="dialog"][aria-label="Keyboard shortcuts"]')?.textContent).toContain("⌘ N");
    await act(async()=>window.dispatchEvent(new KeyboardEvent("keydown",{key:"Escape",bubbles:true})));
    expect(host.querySelector('[aria-label="Keyboard shortcuts"]')).toBeNull();
    expect(api.save).not.toHaveBeenCalled();
    await act(async()=>menuHarness.handler?.("chatmark.workspace.manage"));
    expect(host.querySelector(".workspace-manager")).not.toBeNull();
  });
  it("opens the Memory settings source in its conversation and closes settings",async()=>{
    vi.mocked(api.memory).mockResolvedValue([{id:"memory",title:"Saved decision",content:"A durable decision",tags:[],scope:"workspace",conversation_id:null,source:{conversation_id:"second",message_id:"second-message"},created_at:"2026-10-13T09:00:00Z",updated_at:"2026-10-13T09:00:00Z",revision:"revision"}]);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Settings"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button=>button.textContent==="Memory")!.click());
    expect(host.querySelector(".memory-preview")?.textContent).toContain("A durable decision");
    await act(async()=>host.querySelector<HTMLButtonElement>(".memory-metadata button")!.click());
    expect(host.querySelector(".settings-nav")).toBeNull();
    expect(host.querySelector(".conversation-row.active")?.textContent).toContain("Second conversation");
    expect(api.save).not.toHaveBeenCalled();
  });

  it("switches to configured recent workspaces but rejects unknown menu paths", async () => {
    await mount();
    vi.mocked(api.switchWorkspace).mockResolvedValue({...settingsFixture,workspace_root:"/workspace/two"});
    await act(async()=>menuHarness.handler?.("chatmark.workspace.recent:/unknown"));
    expect(api.switchWorkspace).not.toHaveBeenCalled();
    await act(async()=>menuHarness.handler?.("chatmark.workspace.recent:/workspace/two"));
    expect(api.switchWorkspace).toHaveBeenCalledWith("/workspace/two");
  });

  it("removes only the selected schedule and keeps its conversation", async () => {
    const task={id:"task",name:"Daily report",conversation_id:"first",prompt:"Find news",provider_id:"ollama",model:"old-model",thinking_mode:"off",skill_ids:[],files_enabled:true,web_enabled:true,enabled:true,schedule:{frequency:"daily" as const,time:"09:00",days:[]},created_at:"",updated_at:"",next_run:null,last_run:null,scheduler_registered:true};
    vi.mocked(api.tasks).mockResolvedValue([task]);
    vi.mocked(api.deleteTask).mockResolvedValue();
    const confirm=vi.fn().mockReturnValue(false);
    vi.stubGlobal("confirm",confirm);
    await mount();
    await act(async()=>menuHarness.handler?.("chatmark.view.tasks"));
    await act(async()=>host.querySelector<HTMLButtonElement>(".task-select")!.click());
    await act(async()=>menuHarness.handler?.("chatmark.conversation.trash"));
    expect(host.querySelector('[role="dialog"]')).toBeNull();
    await act(async()=>menuHarness.handler?.("chatmark.task.remove"));
    expect(api.deleteTask).not.toHaveBeenCalled();
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("The conversation and its messages will be kept"));
    confirm.mockReturnValue(true);
    await act(async()=>menuHarness.handler?.("chatmark.task.remove"));
    expect(api.deleteTask).toHaveBeenCalledWith("task");
    expect(api.delete).not.toHaveBeenCalled();
    await act(async()=>menuHarness.handler?.("chatmark.view.conversations"));
    expect(host.querySelector(".task-list")).toBeNull();
  });

  it.each(["run", "stop", "toggle", "edit"] as const)("routes the task %s command to the explicitly selected task", async action => {
    const task={id:"task",name:"Daily report",conversation_id:"first",prompt:"Find news",provider_id:"ollama",model:"old-model",thinking_mode:"off",skill_ids:[],files_enabled:true,web_enabled:true,enabled:true,schedule:{frequency:"daily" as const,time:"09:00",days:[]},created_at:"",updated_at:"",next_run:null,last_run:action==="stop"?{id:"run",started_at:"",finished_at:null,status:"queued" as const,error:null}:null,scheduler_registered:true};
    vi.mocked(api.tasks).mockResolvedValue([task]);
    vi.mocked(api.runTask).mockResolvedValue();
    vi.mocked(api.stopTask).mockResolvedValue();
    vi.mocked(api.enableTask).mockResolvedValue();
    await mount();
    await act(async()=>menuHarness.handler?.("chatmark.view.tasks"));
    await act(async()=>menuHarness.handler?.(`chatmark.task.${action}`));
    expect(api.runTask).not.toHaveBeenCalled();
    expect(api.stopTask).not.toHaveBeenCalled();
    expect(api.enableTask).not.toHaveBeenCalled();
    expect(host.querySelector('[aria-label="Schedule task"]')).toBeNull();
    await act(async()=>host.querySelector<HTMLButtonElement>(".task-select")!.click());
    await act(async()=>menuHarness.handler?.(`chatmark.task.${action}`));
    if(action==="run")expect(api.runTask).toHaveBeenCalledWith("task");
    if(action==="stop")expect(api.stopTask).toHaveBeenCalledWith("task","run");
    if(action==="toggle")expect(api.enableTask).toHaveBeenCalledWith("task",false);
    if(action==="edit")expect(host.querySelector('[aria-label="Schedule task"]')).not.toBeNull();
  });

  it("opens scheduling through the native menu for the current conversation",async()=>{
    await mount();
    await act(async()=>menuHarness.handler?.("chatmark.task.schedule"));
    expect(host.querySelector('[role="dialog"][aria-label="Schedule task"]')).not.toBeNull();
    expect(api.saveTask).not.toHaveBeenCalled();
  });

  it("does not resynchronize native menus for each streamed text chunk", async () => {
    await mount();
    const pending=deferred<Conversation>();
    vi.mocked(api.generate).mockReturnValue(pending.promise);
    await act(async()=>menuHarness.handler?.("chatmark.conversation.trash"));
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".modal-footer button")].find(button=>button.textContent==="Cancel")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.textContent?.includes("Continue reply"))!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    vi.mocked(api.updateMenu).mockClear();
    for(let index=0;index<4;index++)await act(async()=>generationHarness.handler?.({conversation_id:"first",kind:"content",delta:"Live response. "}));
    expect(api.updateMenu).not.toHaveBeenCalled();
    expect(host.querySelector(".toast")).toBeNull();
    await act(async()=>pending.resolve(first));
  });
  it("routes File export and archive commands to the current conversation", async () => {
    vi.mocked(api.chooseExportFolder).mockResolvedValue("/export");
    vi.mocked(api.exportConversation).mockResolvedValue("/export/chat.md");
    await mount();
    await act(async()=>menuHarness.handler?.("chatmark.export"));
    expect(api.exportConversation).toHaveBeenCalledWith("first","/export",false);
    await act(async()=>menuHarness.handler?.("chatmark.archive"));
    expect(api.archive).toHaveBeenCalledWith("first",true);
  });
  it("archives a selected locked conversation from File without unlocking it", async () => {
    const locked={...first,encrypted:true};
    vi.mocked(api.list).mockResolvedValue([locked,second]);
    localStorage.setItem("chatmark-active-conversation","first");
    await mount();
    expect(host.querySelector(".locked-conversation")).not.toBeNull();
    await act(async()=>menuHarness.handler?.("chatmark.archive"));
    expect(api.archive).toHaveBeenCalledWith("first",true);
    expect(api.unlock).not.toHaveBeenCalled();
  });
  it("discards an unsaved conversation from its toolbar without deleting a file", async () => {
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="New conversation"]')!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Conversation actions"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".conversation-toolbox-menu button")].find(button=>button.textContent==="Move to Trash…")!.click());
    expect(host.querySelector(".modal h2")?.textContent).toContain("Discard");
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".modal-footer button")].find(button=>button.textContent==="Discard")!.click());
    expect(api.delete).not.toHaveBeenCalled();
  });
  it("offers Undo in a temporary notice rather than the conversation toolbar", async () => {
    await mount();
    expect(host.querySelector(".top-actions")?.textContent).not.toContain("Undo");
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].find(button=>button.textContent==="Delete")!.click());
    expect(host.querySelector(".undo-toast")?.textContent).toContain("Undo");
    await act(async()=>host.querySelector<HTMLButtonElement>(".undo-toast button")!.click());
    expect(api.save).toHaveBeenLastCalledWith(expect.objectContaining({id:"first",messages:expect.arrayContaining([expect.objectContaining({state:"active"})])}));
    expect(host.querySelector(".undo-toast")).toBeNull();
  });
  it("expires the conversation update notice after four seconds", async () => {
    await mount();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].find(button=>button.textContent==="Delete")!.click());
    await act(async()=>vi.advanceTimersByTime(3999));
    expect(host.querySelector(".undo-toast")).not.toBeNull();
    await act(async()=>vi.advanceTimersByTime(1));
    expect(host.querySelector(".undo-toast")).toBeNull();
  });
  it("keeps toolbar actions short and orders conversation menus by purpose", async () => {
    await mount();
    const toolbar=host.querySelector(".top-actions")!;
    const toolbarButtons=[...toolbar.querySelectorAll<HTMLButtonElement>(":scope > button")];
    expect(toolbarButtons.slice(0,2).map(button=>button.getAttribute("aria-label"))).toEqual(["Rename conversation","Edit Tags"]);
    expect(toolbarButtons[2].textContent).toContain("Context");
    await act(async()=>toolbar.querySelector<HTMLButtonElement>('[aria-label="Conversation actions"]')!.click());
    expect([...host.querySelectorAll<HTMLButtonElement>(".conversation-toolbox-menu button")].map(button=>button.textContent)).toEqual([
      "Move to Folder","Pin","Schedule task…","Archive","Encrypt conversation…","Export Conversation…","Move to Trash…",
    ]);
    await act(async()=>host.querySelector<HTMLElement>(".conversation-row")!.dispatchEvent(new MouseEvent("contextmenu",{bubbles:true})));
    expect([...host.querySelectorAll<HTMLButtonElement>(".context-menu button")].map(button=>button.textContent)).toEqual([
      "Rename","Move to Folder","Edit Tags","Pin","Archive","Move to Trash…",
    ]);
  });
  it("opens Rename and Tags from the toolbar and archives from the actions menu", async () => {
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('.top-actions [aria-label="Rename conversation"]')!.click());
    expect(host.querySelector('[role="dialog"][aria-label="Rename conversation"]')).not.toBeNull();
    await act(async()=>host.querySelector<HTMLButtonElement>('[role="dialog"][aria-label="Rename conversation"] button[type="button"]')!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('.top-actions [aria-label="Edit Tags"]')!.click());
    expect(host.querySelector('.modal h2')?.textContent).toBe("Tags");
    await act(async()=>host.querySelector<HTMLButtonElement>('.modal-footer button')!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Conversation actions"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".conversation-toolbox-menu button")].find(button=>button.textContent==="Archive")!.click());
    expect(api.archive).toHaveBeenCalledWith("first",true);
  });
  it("references another conversation and one of its messages with @", async () => {
    vi.mocked(api.append).mockImplementation(async (_id, input) => ({...first,messages:[...first.messages,{...first.messages[0],id:"new-user",content:input.content,attachments:input.attachments}]}));
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Add reference"]')!.click());
    expect(host.querySelector<HTMLTextAreaElement>(".composer textarea")?.value).toBe("@");
    expect(host.querySelector('.reference-picker-menu [role="option"]')?.textContent).toBe("Second conversation");
    await act(async()=>host.querySelector<HTMLTextAreaElement>(".composer textarea")!.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true})));
    expect(host.querySelector(".pending-attachments")?.textContent).toContain("Second conversation");
    expect(host.querySelector<HTMLTextAreaElement>(".composer textarea")?.value).toBe("");
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Add reference"]')!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Show messages in Second conversation"]')!.click());
    expect(host.querySelectorAll('.reference-picker-message')).toHaveLength(1);
    await act(async()=>host.querySelector<HTMLButtonElement>('.reference-picker-message')!.click());
    expect(host.querySelector(".pending-attachments")?.textContent).toContain("user:");
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.textContent?.includes("Add to chat"))!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.append).toHaveBeenCalledWith("first",expect.objectContaining({attachments:[
      expect.objectContaining({kind:"conversation",path:"second"}),
      expect.objectContaining({kind:"message",path:"second/second-message"}),
    ]}));
    await act(async()=>host.querySelector<HTMLButtonElement>('.attachments .reference-link')!.click());
    expect(api.load).toHaveBeenCalledWith("second");
    expect(host.querySelector(".messages")?.textContent).toContain("Body of Second conversation");
  });
  it("pastes an image and sends it without requiring message text", async () => {
    vi.useRealTimers();
    vi.mocked(api.attachImage).mockResolvedValue({id:"image-1",name:"pasted.png",kind:"image",path:".chatmark/assets/first/pasted.png",copied:true});
    vi.mocked(api.append).mockResolvedValue(structuredClone(first));
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button => button.textContent?.includes("Add to chat"))!.click());
    const file=new File([new Uint8Array([137,80,78,71,13,10,26,10])],"screenshot.png",{type:"image/png"});
    const paste=new Event("paste",{bubbles:true,cancelable:true});
    Object.defineProperty(paste,"clipboardData",{value:{items:[{kind:"file",type:"image/png",getAsFile:()=>file}],getData:()=>""}});
    await act(async()=>{host.querySelector<HTMLTextAreaElement>(".composer textarea")!.dispatchEvent(paste);await new Promise(resolve=>setTimeout(resolve,50))});
    expect(paste.defaultPrevented).toBe(true);
    expect(host.querySelector(".pending-image-preview")).not.toBeNull();
    const send=host.querySelector<HTMLButtonElement>(".send-primary")!;
    expect(send.disabled).toBe(false);
    await act(async()=>send.click());
    expect(api.attachImage).toHaveBeenCalledWith("first",expect.any(String),"image/png");
    expect(api.append).toHaveBeenCalledWith("first",expect.objectContaining({content:"",attachments:[expect.objectContaining({kind:"image"})]}));
  });
  it("shows a saved image in the message", async () => {
    const image={id:"image-1",name:"pasted.png",kind:"image",path:".chatmark/assets/first/pasted.png",copied:true};
    const withImage={...first,messages:[{...first.messages[0],attachments:[image]}]};
    vi.mocked(api.load).mockResolvedValue(withImage);
    vi.mocked(api.readImageAttachment).mockResolvedValue("data:image/png;base64,iVBORw0KGgo=");
    await mount();
    expect(api.readImageAttachment).toHaveBeenCalledWith("first","image-1");
    expect(host.querySelector<HTMLImageElement>(".message-image")?.src).toContain("data:image/png;base64,");
  });
  it("places the unframed theme toggle on the system prompt row and switches themes without saving settings", async () => {
    await mount();
    const sidebar = host.querySelector<HTMLButtonElement>(".topbar .sidebar-toggle")!;
    const theme = host.querySelector<HTMLButtonElement>(".conversation-meta-row .theme-toggle")!;
    expect(sidebar.querySelector("svg")?.getAttribute("width")).toBe("18");
    expect(theme.querySelector("svg")?.getAttribute("width")).toBe("17");
    expect(theme.getAttribute("aria-label")).toBe("Switch to night mode");
    expect(theme.classList.contains("header-icon-button")).toBe(false);
    expect(host.querySelector(".topbar .theme-toggle")).toBeNull();
    expect(theme.previousElementSibling?.textContent).toBe("System prompt");
    expect(host.querySelector<HTMLElement>(".shell")!.style.colorScheme).toBe("light");
    await act(async () => theme.click());
    expect(theme.getAttribute("aria-label")).toBe("Switch to day mode");
    expect(host.querySelector<HTMLElement>(".shell")!.style.colorScheme).toBe("dark");
    expect(api.saveSettings).not.toHaveBeenCalled();
  });
  it("keeps Context at the right edge of the conversation tools", async () => {
    await mount();
    const actions = host.querySelector(".top-actions")!;
    expect(actions.lastElementChild?.textContent).toContain("Context");
    await act(async () => (actions.lastElementChild as HTMLButtonElement).click());
    expect(host.querySelector(".context-panel")).not.toBeNull();
  });
  it("shows a saved model name while keeping its OpenRouter ID for selection", async () => {
    const model = "openai/gpt-4";
    const chat = {...first, default_provider: "router", default_model: model};
    vi.mocked(api.settings).mockResolvedValue({
      ...settingsFixture,
      default_provider: "router",
      default_model: model,
      providers: [{...settingsFixture.providers[0], id: "router", name: "OpenRouter", kind: "openrouter", models: [model], model_names: {[model]: "GPT-4"}}],
    });
    vi.mocked(api.list).mockResolvedValue([chat]);
    vi.mocked(api.load).mockResolvedValue(chat);
    await mount();
    const picker = host.querySelector<HTMLButtonElement>(".model-picker")!;
    expect(picker.textContent).toContain("GPT-4");
    expect(picker.title).not.toContain(model);
    await act(async () => picker.click());
    const option = host.querySelector<HTMLButtonElement>('.model-picker-option[role="option"]')!;
    expect(option.textContent).toContain("GPT-4");
    expect(option.textContent).not.toContain(model);
    expect(option.querySelector("small")).toBeNull();
  });
  it("shows a model ID only when no human-readable name is available", async () => {
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('.composer button[aria-label="Provider and model"]')!.click());
    const option = host.querySelector<HTMLButtonElement>('.composer .model-picker-option[role="option"]')!;
    expect(option.textContent).toContain("old-model");
  });
  it("scrolls to the latest message when opening another conversation", async () => {
    await mount();
    const messages = host.querySelector<HTMLElement>(".messages")!;
    Object.defineProperty(messages, "scrollHeight", {value: 1200, configurable: true});
    messages.scrollTop = 100;
    await clickConversation("Second conversation");
    expect(messages.scrollTop).toBe(1200);
  });
  it("opens a Markdown conversation path inside the app",async()=>{
    const source={...first,messages:[{...first.messages[0],content:"**Royal titles** (file `History/royal_titles.md`)"}]};
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="second"?second:source));
    vi.mocked(api.resolveConversationPath).mockResolvedValue(second);
    await mount();
    await act(async()=>host.querySelector<HTMLAnchorElement>(".markdown a")!.click());
    expect(api.resolveConversationPath).toHaveBeenCalledWith("/workspace/one","History/royal_titles.md");
    expect(host.querySelector(".conversation-row.active")?.textContent).toContain("Second conversation");
  });
  it("ignores a late path lookup after the user selects another chat",async()=>{
    const pending=deferred<ConversationMeta>();
    const source={...first,messages:[{...first.messages[0],content:"[Royal titles](History/royal_titles.md)"}]};
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="second"?second:source));
    vi.mocked(api.resolveConversationPath).mockReturnValue(pending.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLAnchorElement>(".markdown a")!.click());
    await clickConversation("Second conversation");
    await act(async()=>pending.resolve(first));
    expect(host.querySelector(".conversation-row.active")?.textContent).toContain("Second conversation");
  });
  it("jumps to a linked message even when its conversation is already open",async()=>{
    const source={...first,messages:[{...first.messages[0],content:"[Source](History/source.md#first-message)"}]};
    vi.mocked(api.load).mockResolvedValue(source);vi.mocked(api.resolveConversationPath).mockResolvedValue(first);
    await mount();
    const messages=host.querySelector<HTMLElement>(".messages")!;
    messages.scrollTop=200;messages.getBoundingClientRect=()=>({top:40} as DOMRect);
    host.querySelector<HTMLElement>('[data-message-id="first-message"]')!.getBoundingClientRect=()=>({top:300} as DOMRect);
    await act(async()=>host.querySelector<HTMLAnchorElement>(".markdown a")!.click());
    expect(messages.scrollTop).toBe(444);
  });
  it("does not show a stale link error in a different selected conversation",async()=>{
    const pending=deferred<ConversationMeta>();
    const source={...first,messages:[{...first.messages[0],content:"[Royal titles](History/royal_titles.md)"}]};
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="second"?second:source));
    vi.mocked(api.resolveConversationPath).mockReturnValue(pending.promise);
    await mount();await act(async()=>host.querySelector<HTMLAnchorElement>(".markdown a")!.click());
    await clickConversation("Second conversation");await act(async()=>pending.reject(new Error("Old source disappeared")));
    expect(host.querySelector(".toast")).toBeNull();
  });
  it("opens a newly discovered encrypted conversation without bypassing its lock",async()=>{
    const source={...first,messages:[{...first.messages[0],content:"[Private source](History/private.md)"}]};
    const secured={...conversationFixture("secured","Private source"),encrypted:true};
    vi.mocked(api.load).mockImplementation(async id=>{if(id==="secured")throw new Error("Conversation is locked");return source});
    vi.mocked(api.resolveConversationPath).mockResolvedValue(secured);
    await mount();await act(async()=>host.querySelector<HTMLAnchorElement>(".markdown a")!.click());
    expect(host.querySelector(".locked-conversation")?.textContent).toContain("Conversation is locked");
    expect(host.querySelector(".conversation-row.active")?.textContent).toContain("Private source");
    expect(api.unlock).not.toHaveBeenCalled();
  });
  it("keeps streaming reasoning, status and tools at the same scroll end", async () => {
    const pending=deferred<Conversation>();
    vi.mocked(api.generate).mockReturnValue(pending.promise);
    await mount();
    const messages=host.querySelector<HTMLElement>(".messages")!;
    let height=1000;
    Object.defineProperty(messages,"scrollHeight",{get:()=>height,configurable:true});
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.textContent?.includes("Continue reply"))!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(messages.dataset.streaming).toBe("true");
    expect(messages.scrollTop).toBe(height);
    for(const chunk of [
      {kind:"reasoning",delta:"Planning a response. "},
      {kind:"status",delta:"Generating response…"},
      {kind:"reasoning",delta:"Checking the result. "},
      {kind:"status",delta:"Reading page…"},
      {kind:"content",delta:"The result is ready. "},
    ] as const){
      height+=30;
      await act(async()=>generationHarness.handler?.({conversation_id:"first",...chunk}));
      expect(messages.scrollTop).toBe(height);
    }
    height+=40;
    await act(async()=>toolHarness.handler?.({conversation_id:"first",workspace_root:settingsFixture.workspace_root,message_id:"answer",call_id:"call",name:"read_web_page",target:"https://example.com",status:"started"}));
    expect(messages.scrollTop).toBe(height);
    await act(async()=>pending.resolve(first));
    expect(messages.dataset.streaming).toBe("false");
  });
  it("uses the selected send mode for Command-Enter without running it on selection", async () => {
    vi.mocked(api.append).mockResolvedValue(structuredClone(first));
    await mount();
    expect(host.querySelector<HTMLButtonElement>(".send-primary")?.textContent).toBe("Send");
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button => button.textContent?.includes("Add to chat"))!.click());
    expect(api.append).not.toHaveBeenCalled();
    expect(host.querySelector<HTMLButtonElement>(".send-primary")?.disabled).toBe(true);
    expect(host.querySelector(".send-actions")?.classList.contains("send-actions-disabled")).toBe(true);
    await act(async () => {
      const input = host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(input, "Only save this");
      input.dispatchEvent(new Event("input", {bubbles: true}));
    });
    expect(host.querySelector(".send-actions")?.classList.contains("send-actions-disabled")).toBe(false);
    await act(async () => host.querySelector<HTMLTextAreaElement>(".composer textarea")!.dispatchEvent(new KeyboardEvent("keydown", {key: "Enter", metaKey: true, bubbles: true})));
    expect(api.append).toHaveBeenCalledWith("first", expect.objectContaining({content: "Only save this"}));
    expect(api.generate).not.toHaveBeenCalled();
  });
  it("shows pinned conversations above Chats without duplicating them in folders", async () => {
    const pinned = {...first, pinned: true, folder: "Some"};
    vi.mocked(api.list).mockResolvedValue([pinned, second]);
    vi.mocked(api.folders).mockResolvedValue([{path: "Some", name: "Some"}]);
    vi.mocked(api.load).mockImplementation(async id => structuredClone(id === "first" ? pinned : second));
    await mount();
    const section = host.querySelector(".pinned-section")!;
    expect(section.querySelector<HTMLButtonElement>(".pinned-root")?.getAttribute("aria-expanded")).toBe("true");
    expect(section.querySelector(".conversation-row")?.textContent).toContain("First conversation");
    expect(host.querySelector(".conversation-tree")?.firstElementChild).toBe(section);
    expect(host.querySelectorAll(".conversation-row")).toHaveLength(2);
    expect(host.querySelector(".folder-row")?.textContent).toContain("Some");
    await act(async () => host.querySelector<HTMLButtonElement>(".pinned-root")!.click());
    expect(section.querySelector(".conversation-row")).toBeNull();
    await act(async () => host.querySelector<HTMLButtonElement>(".sidebar-tabs button:nth-of-type(2)")!.click());
    expect(host.querySelector(".pinned-section")).toBeNull();
  });
  it("collapses Chats without hiding its drop target or the Archive", async () => {
    vi.mocked(api.list).mockResolvedValue([first, {...second, archived: true}]);
    vi.mocked(api.folders).mockResolvedValue([{path: "Some", name: "Some"}]);
    await mount();
    const chats = host.querySelector<HTMLButtonElement>(".chats-root")!;
    expect(chats.getAttribute("aria-expanded")).toBe("true");
    expect(host.querySelector(".conversation-row")).not.toBeNull();
    expect(host.querySelector(".folder-row")).not.toBeNull();
    await act(async () => chats.click());
    expect(chats.getAttribute("aria-expanded")).toBe("false");
    expect(chats.textContent).toContain("Chats");
    expect(host.querySelector(".conversation-row")).toBeNull();
    expect(host.querySelector(".folder-row")).toBeNull();
    await act(async () => host.querySelector<HTMLButtonElement>(".sidebar-tabs button:nth-of-type(2)")!.click());
    expect(host.querySelector(".chats-root")).toBeNull();
    expect(host.querySelector(".conversation-row")).not.toBeNull();
    await act(async () => host.querySelector<HTMLButtonElement>(".sidebar-tabs button:first-of-type")!.click());
    expect(host.querySelector(".chats-root")?.getAttribute("aria-expanded")).toBe("false");
    await act(async () => host.querySelector<HTMLButtonElement>(".chats-root")!.click());
    expect(host.querySelector(".chats-root")?.getAttribute("aria-expanded")).toBe("true");
    expect(host.querySelector(".conversation-row")).not.toBeNull();
    expect(host.querySelector(".folder-row")).not.toBeNull();
    await act(async () => host.querySelector<HTMLButtonElement>(".chats-root")!.click());
    vi.mocked(api.search).mockResolvedValue([first]);
    await search("First");
    expect(host.querySelector(".chats-root")?.getAttribute("aria-expanded")).toBe("true");
    expect(host.querySelector(".conversation-row")).not.toBeNull();
  });
  it("starts folders and conversation branches collapsed after each mount", async () => {
    const branch = {...second, parent_conversation_id: first.id, forked_from_message_id: first.messages[0].id};
    const folderConversation = {...conversationFixture("in-folder", "Folder conversation"), folder: "Some"};
    vi.mocked(api.list).mockResolvedValue([first, branch, folderConversation]);
    vi.mocked(api.folders).mockResolvedValue([{path: "Some", name: "Some"}]);
    await mount();
    expect(host.querySelector(".conversation-tree")?.textContent).not.toContain("Second conversation");
    expect(host.querySelector(".conversation-tree")?.textContent).not.toContain("Folder conversation");
    await act(async () => host.querySelector<HTMLButtonElement>(".conversation-tree > .tree-item > .conversation-row .disclosure")!.click());
    await act(async () => host.querySelector<HTMLButtonElement>(".folder-row .disclosure")!.click());
    expect(host.querySelector(".conversation-tree")?.textContent).toContain("Second conversation");
    expect(host.querySelector(".conversation-tree")?.textContent).toContain("Folder conversation");
    await act(async () => root.unmount());
    root = createRoot(host);
    await mount();
    expect(host.querySelector(".conversation-tree")?.textContent).not.toContain("Second conversation");
    expect(host.querySelector(".conversation-tree")?.textContent).not.toContain("Folder conversation");
  });
  it("keeps folders above conversations at every level without changing their own sort order", async () => {
    const newestRoot = {...first, title: "Zebra chat", updated_at: "2026-10-02T09:00:00Z"};
    const olderRoot = {...second, title: "Apple chat"};
    const newestNested = {...conversationFixture("folder-zebra", "Zebra nested"), folder: "Alpha", updated_at: "2026-10-02T09:00:00Z"};
    const olderNested = {...conversationFixture("folder-apple", "Apple nested"), folder: "Alpha"};
    vi.mocked(api.list).mockResolvedValue([olderRoot, newestNested, olderNested, newestRoot]);
    vi.mocked(api.folders).mockResolvedValue([
      {path: "Zoo", name: "Zoo"},
      {path: "Alpha/Charlie", name: "Charlie"},
      {path: "Alpha", name: "Alpha"},
      {path: "Alpha/Beta", name: "Beta"},
    ]);
    await mount();
    const labels = (container: Element, selector: string) => [...container.querySelectorAll<HTMLElement>(selector)]
      .map(item => item.querySelector(":scope > .folder-row, :scope > .conversation-row")?.textContent?.trim());
    const tree = host.querySelector(".conversation-tree")!;
    expect(labels(tree, ":scope > .tree-item")).toEqual(["Alpha", "Zoo", "Zebra chat", "Apple chat"]);
    const alpha = tree.querySelector<HTMLElement>(":scope > .tree-item")!;
    await act(async () => alpha.querySelector<HTMLButtonElement>(".folder-row .disclosure")!.click());
    expect(labels(alpha, ":scope > .tree-children > .tree-item")).toEqual(["Beta", "Charlie", "Zebra nested", "Apple nested"]);
    await act(async () => {
      const sort = host.querySelector<HTMLSelectElement>('[title="Sort conversations"]')!;
      sort.value = "title";
      sort.dispatchEvent(new Event("change", {bubbles: true}));
    });
    expect(labels(tree, ":scope > .tree-item")).toEqual(["Alpha", "Zoo", "Apple chat", "Zebra chat"]);
    expect(labels(alpha, ":scope > .tree-children > .tree-item")).toEqual(["Beta", "Charlie", "Apple nested", "Zebra nested"]);
  });
  it("hides the pinned section after the last conversation is unpinned", async () => {
    let pinned = {...first, pinned: true};
    vi.mocked(api.list).mockImplementation(async () => [pinned, second]);
    vi.mocked(api.load).mockImplementation(async id => structuredClone(id === "first" ? pinned : second));
    vi.mocked(api.pinConversation).mockImplementation(async (_id, value) => {
      pinned = {...pinned, pinned: value};
      return pinned;
    });
    await mount();
    await act(async () => host.querySelector(".pinned-section .conversation-row")!.dispatchEvent(new MouseEvent("contextmenu", {bubbles: true})));
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".context-menu button")].find(button => button.textContent === "Unpin")!.click());
    expect(api.pinConversation).toHaveBeenCalledWith("first", false);
    expect(host.querySelector(".pinned-section")).toBeNull();
    expect(host.querySelector(".conversation-tree > .tree-item")?.textContent).toContain("First conversation");
  });
  it("shows Restore but no Pin or Unpin action for archived conversations", async () => {
    const archived = {...first, archived: true, pinned: true};
    vi.mocked(api.list).mockResolvedValue([archived, second]);
    vi.mocked(api.load).mockImplementation(async id => structuredClone(id === "first" ? archived : second));
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>(".sidebar-tabs button:nth-of-type(2)")!.click());
    await clickConversation("First conversation");
    const row = host.querySelector(".conversation-row")!;
    expect(row.querySelector(".lucide-pin")).toBeNull();
    await act(async () => row.dispatchEvent(new MouseEvent("contextmenu", {bubbles: true})));
    const labels = [...host.querySelectorAll<HTMLButtonElement>(".context-menu button")].map(button => button.textContent?.trim());
    expect(labels).toEqual(["Restore", "Move to Trash…"]);
    expect(host.querySelector(".topbar .title-input")?.tagName).toBe("STRONG");
    expect(host.querySelector(".composer")).toBeNull();
    expect(host.querySelector('[aria-label="Conversation actions"]')).toBeNull();
    expect(host.querySelector(".message-actions")?.textContent).toBe("Copy");
    expect(host.querySelector('[aria-label="Restore conversation"]')).not.toBeNull();
    expect(host.querySelector('[aria-label="Move to Trash"]')).not.toBeNull();
    expect(api.pinConversation).not.toHaveBeenCalled();
  });
  it("saves a message without generation, then generates its pending response", async () => {
    let saved = structuredClone(first);
    vi.mocked(api.load).mockImplementation(async id => structuredClone(id === "first" ? saved : second));
    vi.mocked(api.append).mockImplementation(async (_id, message) => {
      saved = {...saved, messages: [...saved.messages, {...saved.messages[0], id: "new-user", content: message.content}]};
      return structuredClone(saved);
    });
    vi.mocked(api.generate).mockImplementation(async () => structuredClone(saved));
    await mount();
    await act(async () => {
      const input = host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(input, "Saved for later");
      input.dispatchEvent(new Event("input", {bubbles: true}));
    });
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button => button.textContent?.includes("Add to chat"))!.click());
    const sendButton = host.querySelector<HTMLButtonElement>(".send-primary")!;
    expect(sendButton.textContent).toBe("Add to chat");
    expect(sendButton.querySelector("svg")?.getAttribute("class")).toContain("lucide-send");
    expect(api.append).not.toHaveBeenCalled();
    await act(async () => sendButton.click());
    expect(api.append).toHaveBeenCalledOnce();
    expect(api.generate).not.toHaveBeenCalled();
    expect(host.querySelector(".messages")?.textContent).toContain("Saved for later");
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button => button.querySelector("strong")?.textContent === "Continue reply")!.click());
    expect(sendButton.textContent).toBe("Continue reply");
    expect(sendButton.querySelector("svg")?.getAttribute("class")).toContain("lucide-sparkles");
    expect(api.generate).not.toHaveBeenCalled();
    await act(async () => sendButton.click());
    expect(api.generate).toHaveBeenCalledWith("first");
    expect(api.append).toHaveBeenCalledOnce();
  });
  it("attaches a selected skill to the next user message without adding it to message text", async () => {
    vi.mocked(api.skills).mockResolvedValue([{id:"explain-code",name:"Explain Code",description:"Explain unfamiliar code",content:"---\nname: Explain Code\ndescription: Explain unfamiliar code\n---\nExplain clearly."}]);
    vi.mocked(api.append).mockImplementation(async (_id, message) => ({...first,messages:[...first.messages,{...first.messages[0],id:"new-user",content:message.content,skill_ids:message.skill_ids}]}));
    await mount();
    const toolbarButtons = [...host.querySelectorAll<HTMLButtonElement>(".composer-toolbar .attach-button")];
    expect(toolbarButtons.map(button => button.getAttribute("aria-label") || button.getAttribute("title"))).toEqual(["Attach a copy", "Add reference", "Skills", "Tools"]);
    expect(toolbarButtons[2].textContent?.trim()).toBe("");
    await act(async()=>host.querySelector<HTMLButtonElement>(".skill-picker-button")!.click());
    expect(host.querySelector('.skill-picker-menu [role="option"]')?.textContent).toContain("Explain Code");
    await act(async()=>host.querySelector<HTMLButtonElement>('.skill-picker-menu [role="option"]')!.click());
    expect(host.querySelector(".skill-chip")?.textContent).toContain("Explain Code");
    await act(async()=>{
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"Explain this");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.textContent?.includes("Add to chat"))!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.append).toHaveBeenCalledWith("first",expect.objectContaining({content:"Explain this",skill_ids:["explain-code"]}));
    expect(host.querySelector(".skill-chip")).toBeNull();
  });
  it("toggles all tools together and preserves the choice across chats and restarts", async () => {
    await mount();
    const enabled=()=>host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed");
    expect(enabled()).toBe("false");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Tools"]')!.click());
    expect(enabled()).toBe("true");
    expect(host.querySelector(".composer-hint")?.textContent).toContain("Tools enabled");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.textContent?.includes("Continue reply"))!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.generate).toHaveBeenCalledWith("first",true,true);
    await clickConversation("Second conversation");
    expect(enabled()).toBe("false");
    await clickConversation("First conversation");
    expect(enabled()).toBe("true");
    await act(async()=>root.unmount());root=createRoot(host);await mount();
    expect(enabled()).toBe("true");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Tools"]')!.click());
    expect(enabled()).toBe("false");
    await act(async()=>root.unmount());root=createRoot(host);await mount();
    expect(enabled()).toBe("false");
  });
  it("restores an existing web-only preference as unified tools",async()=>{
    localStorage.setItem(`chatmark-web-tools-enabled:${encodeURIComponent(settingsFixture.workspace_root)}:first`,"true");
    await mount();
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("true");
  });
  it("keeps Tools enabled when an unsaved chat gets its permanent ID", async () => {
    vi.mocked(api.append).mockImplementation(async(id,message)=>({
      ...conversationFixture(id),
      messages:[{...first.messages[0],id:"new-user",content:message.content}],
    }));
    vi.mocked(api.generate).mockImplementation(async id=>conversationFixture(id));
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="New conversation"]')!.click());
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("true");
    await act(async()=>{
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"List files");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.generate).toHaveBeenCalledWith("created",true,true);
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(localStorage.getItem(`chatmark-tools-enabled:${encodeURIComponent(settingsFixture.workspace_root)}:created`)).toBe("true");
  });
  it.each(["Add to chat", "Continue reply"])("starts new conversations with Tools enabled and Send after choosing %s", async action => {
    await mount();
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("false");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent===action)!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="New conversation"]')!.click());
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(host.querySelector(".send-primary")?.textContent).toBe("Send");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Tools"]')!.click());
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("false");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="New conversation"]')!.click());
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(host.querySelector(".send-primary")?.textContent).toBe("Send");
  });
  it("keeps Tools disabled when explicitly disabled before saving a new conversation", async () => {
    vi.mocked(api.append).mockImplementation(async(id,message)=>({
      ...conversationFixture(id),messages:[{...first.messages[0],id:"new-user",content:message.content}],
    }));
    vi.mocked(api.generate).mockImplementation(async id=>conversationFixture(id));
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="New conversation"]')!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Tools"]')!.click());
    await act(async()=>{
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"Reply without tools");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.generate).toHaveBeenCalledWith("created");
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("false");
    await clickConversation("Second conversation");
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("false");
  });
  it("shows accessed files and pages without mixing activity between chats", async () => {
    const firstWithReply=structuredClone(first);
    firstWithReply.messages.push({...firstWithReply.messages[0],id:"first-reply",role:"assistant",content:"First reply"});
    const secondWithReply=structuredClone(second);
    secondWithReply.messages.push({...secondWithReply.messages[0],id:"second-reply",role:"assistant",content:"Second reply"});
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="second"?secondWithReply:firstWithReply));
    await mount();
    const file:ToolActivity={conversation_id:"first",workspace_root:settingsFixture.workspace_root,message_id:"first-reply",call_id:"file-1",name:"read_file",target:"Research/report.md",status:"started",arguments:{path:"Research/report.md",start_line:1}};
    await act(async()=>toolHarness.handler?.(file));
    expect(host.querySelector('[data-message-id="first-reply"] .tool-activity-row')?.textContent).toContain("Research/report.md");
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="first-reply"] .tool-activity-panel')?.open).toBe(false);
    expect(host.querySelector(".composer-wrap .tool-activity-panel")).toBeNull();
    expect(host.querySelector('[data-message-id="first-reply"] .tool-activity-row [aria-label="Running tool"]')).not.toBeNull();
    await act(async()=>toolHarness.handler?.({...file,status:"completed",summary:"12 lines returned · 50 total"}));
    expect(host.querySelector('[aria-label="Completed"]')).not.toBeNull();
    const fileRow=host.querySelector<HTMLElement>('[data-message-id="first-reply"] .tool-activity-row')!;
    expect(fileRow.children[1].getAttribute("aria-label")).toBe("Completed");
    await act(async()=>fileRow.click());
    expect(host.querySelector('[data-message-id="first-reply"] .tool-activity-details')?.textContent).toContain("Research/report.md");
    expect(host.querySelector('[data-message-id="first-reply"] .tool-activity-details')?.textContent).toContain("12 lines returned");
    const page:ToolActivity={conversation_id:"second",workspace_root:settingsFixture.workspace_root,message_id:"second-reply",call_id:"page-1",name:"read_web_page",target:"https://example.com/article",status:"failed",arguments:{url:"https://example.com/article"},error:"Web page returned HTTP 403."};
    await act(async()=>toolHarness.handler?.(page));
    expect(host.querySelector(".tool-activity-panel")?.textContent).not.toContain("example.com");
    await clickConversation("Second conversation");
    expect(host.querySelector('[data-message-id="second-reply"] .tool-activity-panel')?.textContent).toContain("https://example.com/article");
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="second-reply"] .tool-activity-panel')?.open).toBe(false);
    expect(host.querySelector(".tool-activity-panel")?.textContent).not.toContain("Research/report.md");
    expect(host.querySelector('[aria-label="Failed"]')).not.toBeNull();
    await act(async()=>host.querySelector<HTMLElement>('[data-message-id="second-reply"] .tool-activity-panel summary')!.click());
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="second-reply"] .tool-activity-panel')?.open).toBe(true);
    await act(async()=>host.querySelector<HTMLElement>('[data-message-id="second-reply"] .tool-activity-row')!.click());
    expect(host.querySelector('[data-message-id="second-reply"] .tool-activity-error')?.textContent).toBe("Web page returned HTTP 403.");
  });
  it("shows file tool activity below a streaming reply and keeps it with the completed reply", async () => {
    const pending=deferred<Conversation>();
    vi.mocked(api.generate).mockReturnValue(pending.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.generate).toHaveBeenCalledWith("first");
    const event:ToolActivity={conversation_id:"first",workspace_root:settingsFixture.workspace_root,message_id:"new-reply",call_id:"search-1",name:"search_files",target:"report",status:"started"};
    await act(async()=>toolHarness.handler?.(event));
    expect(host.querySelector('[data-message-id="stream"] .tool-activity-panel')?.textContent).toContain("report");
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="stream"] .tool-activity-panel')?.open).toBe(true);
    const completed=structuredClone(first);
    completed.messages.push({...completed.messages[0],id:"new-reply",role:"assistant",content:"Found it"});
    await act(async()=>pending.resolve(completed));
    expect(host.querySelector('[data-message-id="new-reply"] .tool-activity-panel')?.textContent).toContain("report");
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="new-reply"] .tool-activity-panel')?.open).toBe(false);
  });
  it("retains all twenty-five tool activities allowed for one answer",async()=>{
    const loaded=structuredClone(first);loaded.messages.push({...loaded.messages[0],id:"budget-reply",role:"assistant",content:"Results"});
    vi.mocked(api.load).mockResolvedValue(loaded);await mount();
    await act(async()=>{for(let index=0;index<25;index++)toolHarness.handler?.({conversation_id:"first",workspace_root:settingsFixture.workspace_root,message_id:"budget-reply",call_id:`call-${index}`,name:"read_file",target:`file-${index}.txt`,status:"completed",summary:"Read file"})});
    const rows=host.querySelectorAll('[data-message-id="budget-reply"] .tool-activity-row');
    expect(rows).toHaveLength(25);expect(rows[0].textContent).toContain("file-0.txt");expect(rows[24].textContent).toContain("file-24.txt");
  });
  it("closes the skill picker on outside click and selects a slash skill with Enter", async () => {
    vi.mocked(api.skills).mockResolvedValue([{id:"explain-code",name:"Explain Code",description:"Explain code",content:"---\nname: Explain Code\ndescription: Explain code\n---\nExplain clearly."}]);
    await mount();
    const trigger=host.querySelector<HTMLButtonElement>(".skill-picker-button")!;
    await act(async()=>trigger.click());
    expect(host.querySelector(".skill-picker-menu")).not.toBeNull();
    await act(async()=>document.body.dispatchEvent(new Event("pointerdown",{bubbles:true})));
    expect(host.querySelector(".skill-picker-menu")).toBeNull();
    await act(async()=>{
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"/ex");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    expect(host.querySelector(".skill-picker-menu")).not.toBeNull();
    await act(async()=>document.body.dispatchEvent(new Event("pointerdown",{bubbles:true})));
    expect(host.querySelector(".skill-picker-menu")).toBeNull();
    await act(async()=>{
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"/expl");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async()=>host.querySelector<HTMLTextAreaElement>(".composer textarea")!.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true})));
    expect(host.querySelector(".skill-chip")?.textContent).toContain("Explain Code");
    expect(host.querySelector<HTMLTextAreaElement>(".composer textarea")?.value).toBe("");
  });
  it("selects a skill when Enter immediately follows a typed slash", async () => {
    vi.mocked(api.skills).mockResolvedValue([{id:"explain-code",name:"Explain Code",description:"Explain code",content:"---\nname: Explain Code\ndescription: Explain code\n---\nExplain clearly."}]);
    await mount();
    await act(async()=>{
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"/");
      input.dispatchEvent(new Event("input",{bubbles:true}));
      input.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true}));
    });
    expect(host.querySelector(".skill-chip")?.textContent).toContain("Explain Code");
    expect(host.querySelector<HTMLTextAreaElement>(".composer textarea")?.value).toBe("");
  });
  it("adds multiple skills with repeated slash shortcuts",async()=>{
    vi.mocked(api.skills).mockResolvedValue([
      {id:"alpha",name:"Alpha",description:"First skill",content:"Instructions"},
      {id:"beta",name:"Beta",description:"Second skill",content:"Instructions"},
    ]);
    await mount();
    const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
    const slash=async()=>{await act(async()=>{Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"/");input.dispatchEvent(new Event("input",{bubbles:true}))});expect(host.querySelector(".skill-picker-menu")).not.toBeNull()};
    await slash();
    await act(async()=>host.querySelector<HTMLButtonElement>('.skill-picker-menu [role="option"]')!.click());
    expect(host.querySelector(".skill-chip")?.textContent).toContain("Alpha");
    await slash();
    await act(async()=>input.dispatchEvent(new KeyboardEvent("keydown",{key:"ArrowDown",bubbles:true,cancelable:true})));
    await act(async()=>input.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true})));
    expect(host.querySelectorAll(".skill-chip")).toHaveLength(2);
    expect(host.querySelectorAll(".skill-chip")[1].textContent).toContain("Beta");
    expect(input.value).toBe("");
    await slash();
  });
  it("continues the latest completed answer without sending the draft", async () => {
    const answered = structuredClone(first);
    answered.messages.push({...answered.messages[0], id: "answer", role: "assistant", content: "Initial answer"});
    vi.mocked(api.load).mockResolvedValue(answered);
    vi.mocked(api.continueReply).mockResolvedValue(answered);
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button => button.querySelector("strong")?.textContent === "Continue reply")!.click());
    expect(api.continueReply).not.toHaveBeenCalled();
    const sendButton = host.querySelector<HTMLButtonElement>(".send-primary")!;
    expect(sendButton.textContent).toBe("Continue reply");
    await act(async () => sendButton.click());
    expect(api.continueReply).toHaveBeenCalledWith("first", "answer");
    expect(api.append).not.toHaveBeenCalled();
  });
  it("asks before compacting an encrypted chat with its actual remote provider", async () => {
    const secured=structuredClone(first);
    secured.encrypted=true;
    secured.messages.push({...secured.messages[0],id:"second-message",role:"assistant",content:"Response"});
    vi.mocked(api.settings).mockResolvedValue({...settingsFixture,providers:[...settingsFixture.providers,{
      ...settingsFixture.providers[0],id:"remote",name:"Remote service",kind:"openai",local:false,
      models:["remote-model"],default_model:"remote-model",
    }]});
    vi.mocked(api.list).mockResolvedValue([secured]);
    vi.mocked(api.load).mockResolvedValue(secured);
    vi.mocked(api.unlock).mockResolvedValue(secured);
    vi.mocked(api.compact).mockResolvedValue(secured);
    const confirm=vi.fn().mockReturnValueOnce(false).mockReturnValueOnce(true);
    vi.stubGlobal("confirm",confirm);
    await mount();
    await unlockCurrentConversation();
    const selectButtons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    expect(selectButtons).toHaveLength(2);
    await act(async()=>selectButtons[0].click());
    await act(async()=>selectButtons[1].click());
    await act(async()=>host.querySelector<HTMLButtonElement>('.composer button[aria-label="Compact model"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.composer [role="option"]')].find(button=>button.textContent?.includes("remote-model"))!.click());
    const compact=host.querySelector<HTMLButtonElement>(".composer-compact-submit")!;
    await act(async()=>compact.click());
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("Remote service"));
    expect(api.compact).not.toHaveBeenCalled();
    await act(async()=>compact.click());
    expect(api.compact).toHaveBeenCalledWith("first",["first-message","second-message"],"remote","remote-model");
  });
  it("uses the chosen Compact model without changing the conversation model", async () => {
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"second-message",role:"assistant",content:"Response"});
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?source:second));
    vi.mocked(api.settings).mockResolvedValue({...settingsFixture,providers:[...settingsFixture.providers,{
      ...settingsFixture.providers[0],id:"other",name:"Other provider",kind:"openai",local:false,
      models:["other-model"],model_names:{"other-model":"Human-readable name"},default_model:"other-model",
    }]});
    vi.mocked(api.compact).mockResolvedValue(source);
    await mount();
    const buttons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>buttons[0].click());
    await act(async()=>buttons[1].click());
    const compactPicker=host.querySelector<HTMLButtonElement>('.composer button[aria-label="Compact model"]')!;
    expect(compactPicker.textContent).toContain("Ollama · old-model");
    await act(async()=>compactPicker.click());
    expect(host.querySelector('.composer .model-picker-default')).toBeNull();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.composer [role="option"]')].find(button=>button.textContent?.includes("Human-readable name"))!.click());
    expect(compactPicker.textContent).toContain("Other provider · Human-readable name");
    expect(host.querySelector<HTMLButtonElement>('.composer button[aria-label="Provider and model"]')).toBeNull();
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    expect(api.compact).toHaveBeenCalledWith("first",["first-message","second-message"],"other","other-model");
  });
  it("uses the composer for Compact without losing a message draft", async () => {
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"second-message",role:"assistant",content:"A longer response"});
    vi.mocked(api.load).mockResolvedValue(source);
    await mount();
    await act(async()=>{
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"Unsent question");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    const selectButtons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>selectButtons[0].click());
    expect(host.querySelector(".compact-bar")).toBeNull();
    expect(host.querySelector(".composer textarea")).toBeNull();
    expect(host.querySelector(".composer-compact-summary")?.textContent).toContain("Choose the other end");
    expect(host.querySelector<HTMLButtonElement>(".composer-compact-submit")?.disabled).toBe(true);
    await act(async()=>selectButtons[1].click());
    expect(host.querySelector(".composer-compact-summary")?.textContent).toContain("2 messages · ~");
    expect(host.querySelector(".composer-compact-summary")?.textContent).toContain("tokens");
    expect(host.querySelector<HTMLButtonElement>(".composer-compact-submit")?.disabled).toBe(false);
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-cancel")!.click());
    expect(host.querySelector<HTMLTextAreaElement>(".composer textarea")?.value).toBe("Unsent question");
    expect(host.querySelector<HTMLButtonElement>(".send-primary")?.textContent).toBe("Send");
  });
  it("disables thinking for an Ollama model without the capability", async () => {
    const withThinking = {...first, thinking_mode: "medium"};
    vi.mocked(api.load).mockResolvedValue(withThinking);
    vi.mocked(api.modelThinkingOptions).mockResolvedValue({modes:["auto"],status:"verified"});
    await mount();
    const picker = host.querySelector<HTMLButtonElement>('button[aria-label="Thinking mode"]')!;
    expect(picker.disabled).toBe(true);
    expect(picker.textContent).toContain("Auto");
    expect(host.querySelector(".thinking-picker-popover")).toBeNull();
    expect(api.modelThinkingOptions).toHaveBeenCalledWith("ollama", "old-model");
  });
  it("does not offer Off when a model requires thinking", async () => {
    vi.mocked(api.modelThinkingOptions).mockResolvedValue({modes:["auto","low","medium","high"],status:"verified"});
    await mount();
    const picker=host.querySelector<HTMLButtonElement>('button[aria-label="Thinking mode"]')!;
    expect(picker.textContent).toContain("Auto");
    await act(async()=>picker.click());
    const modes=[...host.querySelectorAll<HTMLElement>('.thinking-picker-popover [role="option"]')].map(item=>item.textContent);
    expect(modes).toEqual(["Auto","Low","Medium","High"]);
    expect(modes).not.toContain("Off");
  });
  it("falls back to Auto when an OpenAI model is absent from the local registry", async () => {
    const unknown={...first,default_provider:"openai",default_model:"new-openai-model",thinking_mode:"off"};
    vi.mocked(api.settings).mockResolvedValue({...settingsFixture,providers:[...settingsFixture.providers,{
      ...settingsFixture.providers[0],id:"openai",name:"OpenAI",kind:"openai",local:false,models:["new-openai-model"],default_model:"new-openai-model",
    }]});
    vi.mocked(api.load).mockResolvedValue(unknown);
    vi.mocked(api.modelThinkingOptions).mockResolvedValue({modes:["auto"],status:"unknown"});
    await mount();
    expect(api.modelThinkingOptions).toHaveBeenCalledWith("openai","new-openai-model");
    const picker=host.querySelector<HTMLButtonElement>('button[aria-label="Thinking mode"]')!;
    expect(picker.disabled).toBe(true);
    expect(picker.textContent).toContain("Auto");
    expect(picker.title).toContain("unknown");
  });
  it("preserves a selected thinking mode when capability discovery fails", async () => {
    vi.mocked(api.modelThinkingOptions).mockRejectedValue(new Error("offline"));
    await mount();
    const picker=host.querySelector<HTMLButtonElement>('button[aria-label="Thinking mode"]')!;
    expect(picker.textContent).toContain("Off");
    expect(picker.title).toContain("Could not check");
    expect(picker.disabled).toBe(false);
    await act(async()=>picker.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('.thinking-picker-popover [role="option"]')!.click());
    expect(picker.textContent).toContain("Auto");
  });
  it("rechecks thinking after saving connection settings even when its URL is unchanged", async () => {
    vi.mocked(api.saveSettings).mockResolvedValue(structuredClone(settingsFixture));
    await mount();
    expect(api.modelThinkingOptions).toHaveBeenCalledTimes(1);
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Settings"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.modal-footer button')].find(button=>button.textContent==="Save settings")!.click());
    expect(api.modelThinkingOptions).toHaveBeenCalledTimes(2);
  });
  it("opens Thinking above the composer and changes the mode", async () => {
    await mount();
    const picker = host.querySelector<HTMLButtonElement>('button[aria-label="Thinking mode"]')!;
    await act(async () => picker.click());
    expect(picker.getAttribute("aria-expanded")).toBe("true");
    const menu = host.querySelector(".thinking-picker-popover")!;
    expect(menu.querySelectorAll('[role="option"]')).toHaveLength(5);
    await act(async () => [...menu.querySelectorAll<HTMLButtonElement>('[role="option"]')].find(option => option.textContent === "Medium")!.click());
    expect(picker.textContent).toContain("Medium");
    expect(host.querySelector(".thinking-picker-popover")).toBeNull();
    await act(async () => picker.click());
    await act(async () => picker.dispatchEvent(new KeyboardEvent("keydown", {key:"Escape", bubbles:true})));
    expect(host.querySelector(".thinking-picker-popover")).toBeNull();
  });
  it("shows saved chats while Ollama discovery is still pending", async () => {
    const discovery = deferred<ModelCatalog[]>();
    vi.mocked(api.refreshOllamaModels).mockReturnValue(discovery.promise);
    vi.mocked(api.providerModels).mockReturnValue(
      discovery.promise.then((catalogs) => catalogs[0]?.models || []),
    );
    await mount();
    expect(host.querySelector(".markdown")?.textContent).toContain(
      "Body of First conversation",
    );
    expect(api.saveSettings).not.toHaveBeenCalled();
    await act(async () =>
      discovery.resolve([{ provider_id: "ollama", models: ["new-model"] }]),
    );
    await act(async () => host.querySelector<HTMLButtonElement>(".model-picker")!.click());
    expect(host.querySelector(".model-picker-popover")?.textContent).not.toContain("new-model");
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Settings"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button => button.textContent === "Providers")!.click());
    expect(host.querySelector(".provider-model-list")?.textContent).toContain("new-model");
    expect(api.saveSettings).not.toHaveBeenCalled();
  });
  it("opens the model menu on the first click and closes it with Escape", async () => {
    await mount();
    const picker = host.querySelector<HTMLButtonElement>(".model-picker")!;
    await act(async () => picker.click());
    expect(picker.getAttribute("aria-expanded")).toBe("true");
    expect(host.querySelector(".model-picker-popover")?.textContent).toContain("Ollama");
    await act(async () => picker.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
    expect(host.querySelector(".model-picker-popover")).toBeNull();
  });
  it("selects a model from the provider group in the upward menu", async () => {
    vi.mocked(api.settings).mockResolvedValue({
      ...settingsFixture,
      providers: [{...settingsFixture.providers[0], models: ["old-model", "new-model"]}],
    });
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>(".model-picker")!.click());
    const selectedOption = host.querySelector<HTMLButtonElement>('.model-picker-option[aria-selected="true"]')!;
    expect(selectedOption.firstElementChild?.classList.contains("model-picker-check")).toBe(true);
    expect(selectedOption.querySelector(".model-picker-check svg")).toBeTruthy();
    expect(selectedOption.querySelector(".model-picker-name")?.textContent).toBe("old-model");
    const option = [...host.querySelectorAll<HTMLButtonElement>('.model-picker-option[role="option"]')]
      .find(item => item.textContent?.includes("new-model"))!;
    await act(async () => option.click());
    expect(host.querySelector(".model-picker")?.textContent).toContain("new-model");
    expect(host.querySelector(".model-picker-popover")).toBeNull();
  });
  it("restores each model's thinking mode after switching and restarting", async () => {
    vi.mocked(api.settings).mockResolvedValue({
      ...settingsFixture,
      providers: [{...settingsFixture.providers[0], models: ["old-model", "new-model"]}],
    });
    await mount();
    const chooseMode=async(label:string)=>{
      await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Thinking mode"]')!.click());
      await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.thinking-picker-popover [role="option"]')].find(option=>option.textContent===label)!.click());
    };
    const chooseModel=async(label:string)=>{
      await act(async()=>host.querySelector<HTMLButtonElement>('.composer .model-picker')!.click());
      await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.composer .model-picker-option[role="option"]')].find(option=>option.textContent?.includes(label))!.click());
    };
    await chooseMode("Low");
    await chooseModel("new-model");
    expect(host.querySelector('[aria-label="Thinking mode"]')?.textContent).toContain("Auto");
    await chooseMode("High");
    await chooseModel("old-model");
    expect(host.querySelector('[aria-label="Thinking mode"]')?.textContent).toContain("Low");
    await act(async()=>root.unmount());
    root=createRoot(host);
    await mount();
    expect(host.querySelector('[aria-label="Thinking mode"]')?.textContent).toContain("Low");
    await chooseModel("new-model");
    expect(host.querySelector('[aria-label="Thinking mode"]')?.textContent).toContain("High");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="New conversation"]')!.click());
    expect(host.querySelector('[aria-label="Thinking mode"]')?.textContent).toContain("Low");
  });
  it("clears a saved mode when the model confirms it is unsupported", async () => {
    localStorage.setItem("chatmark-model-thinking-modes-v1", JSON.stringify({[JSON.stringify(["ollama", "old-model"])]:"high"}));
    vi.mocked(api.modelThinkingOptions).mockResolvedValue({modes:["auto","off"],status:"verified"});
    await mount();
    expect(host.querySelector('[aria-label="Thinking mode"]')?.textContent).toContain("Auto");
    const saved=JSON.parse(localStorage.getItem("chatmark-model-thinking-modes-v1")!);
    expect(saved[JSON.stringify(["ollama", "old-model"])]).toBe("auto");
  });
  it("pins a model as the default for new conversations and can unpin it", async () => {
    vi.mocked(api.settings).mockResolvedValue({
      ...settingsFixture,
      default_provider: null,
      default_model: null,
    });
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>(".model-picker")!.click());
    expect([...host.querySelectorAll('[role="option"]')].some(item => item.textContent === "Choose model")).toBe(false);
    await act(async () => host.querySelector<HTMLButtonElement>('.model-picker-default[aria-pressed="false"]')!.click());
    expect(api.setDefaultModel).toHaveBeenCalledWith("ollama", "old-model", true);
    expect(host.querySelector('.model-picker-default[aria-pressed="true"]')).not.toBeNull();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="New conversation"]')!.click());
    expect(api.create).not.toHaveBeenCalled();
    expect(host.querySelector(".model-picker")?.textContent).toContain("old-model");
    await act(async () => host.querySelector<HTMLButtonElement>('.model-picker-default[aria-pressed="true"]')!.click());
    expect(api.setDefaultModel).toHaveBeenLastCalledWith("ollama", "old-model", false);
  });
  it("keeps a new untouched conversation virtual and discards it when leaving", async () => {
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="New conversation"]')!.click());
    expect(host.querySelector<HTMLInputElement>(".title-input")?.value).toBe("New conversation");
    expect(api.create).not.toHaveBeenCalled();
    expect(host.querySelector(".conversation-tree")?.textContent).not.toContain("New conversation");
    await act(async () => host.querySelector<HTMLInputElement>(".title-input")!.dispatchEvent(new FocusEvent("blur", {bubbles:true})));
    expect(api.save).not.toHaveBeenCalled();
    await clickConversation("First conversation");
    expect(api.create).not.toHaveBeenCalled();
    expect(host.querySelector<HTMLInputElement>(".title-input")?.value).toBe("First conversation");
  });
  it("shows Reset appearance only in the Appearance section", async () => {
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Settings"]')!.click());
    expect(host.querySelector<HTMLButtonElement>(".appearance-reset button")).toBeNull();
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button => button.textContent === "Appearance")!.click());
    expect(host.querySelector<HTMLButtonElement>(".appearance-reset button")?.textContent).toBe("Reset appearance");
    expect(host.querySelector(".modal-footer")?.textContent).not.toContain("Reset appearance");
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button => button.textContent === "Providers")!.click());
    expect(host.querySelector<HTMLButtonElement>(".appearance-reset button")).toBeNull();
  });
  it("shows installed skills read-only and opens their folder in Finder", async () => {
    vi.mocked(api.skills).mockResolvedValue([{id:"conversation-to-article",name:"Conversation Article",description:"Write an article",content:"---\nname: Conversation Article\ndescription: Write an article\n---\nWrite Markdown."}]);
    vi.mocked(api.openSkillsFolder).mockResolvedValue();
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Settings"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button=>button.textContent==="Skills")!.click());
    expect(host.querySelectorAll(".skill-settings-header-actions .settings-header-action")).toHaveLength(2);
    expect(host.querySelector(".skill-settings-list")?.textContent).toContain("Conversation Article");
    await act(async()=>host.querySelector<HTMLButtonElement>(".skill-settings-row > button")!.click());
    expect(host.querySelector(".skill-settings-preview")?.textContent).toContain("Folder ID: conversation-to-article");
    expect(host.querySelector(".skill-settings-preview pre")?.textContent).toContain("Write Markdown.");
    expect(host.querySelector(".skill-settings-layout textarea")).toBeNull();
    expect(host.querySelector(".settings-title")?.textContent).not.toContain("New skill");
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".skill-settings-header-actions button")].find(button=>button.textContent==="Open in Finder")!.click());
    expect(api.openSkillsFolder).toHaveBeenCalledOnce();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button=>button.textContent==="Compact")!.click());
    expect(host.querySelector<HTMLButtonElement>(".settings-title .settings-header-action")?.textContent).toBe("Restore default");
  });
  it("opens an in-app password dialog and encrypts after matching confirmation", async () => {
    const secured={...first,encrypted:true};
    vi.mocked(api.encrypt).mockResolvedValue(secured);
    vi.mocked(api.list).mockImplementation(async()=>[vi.mocked(api.encrypt).mock.calls.length?secured:first,second]);
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="second"?second:vi.mocked(api.encrypt).mock.calls.length?secured:first));
    await mount();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].find(button=>button.textContent==="Delete")!.click());
    expect(host.querySelector(".undo-toast")?.textContent).toContain("Undo");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Conversation actions"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".conversation-toolbox-menu button")].find(button=>button.textContent==="Encrypt conversation…")!.click());
    const dialog=host.querySelector<HTMLElement>('[role="dialog"][aria-label="Encrypt conversation"]')!;
    expect(dialog).toBeTruthy();
    expect(api.encrypt).not.toHaveBeenCalled();
    const [password,confirmation]=dialog.querySelectorAll<HTMLInputElement>('input[type="password"]');
    const enter=async(input:HTMLInputElement,value:string)=>act(async()=>{
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!.call(input,value);
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await enter(password,"secret");
    await enter(confirmation,"different");
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(dialog.querySelector('[role="alert"]')?.textContent).toBe("Passwords do not match.");
    expect(api.encrypt).not.toHaveBeenCalled();
    await enter(confirmation,"secret");
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(api.encrypt).toHaveBeenCalledWith("first","secret");
    expect(host.querySelector('[role="dialog"][aria-label="Encrypt conversation"]')).toBeNull();
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Conversation actions"]')!.click());
    expect([...host.querySelectorAll<HTMLButtonElement>(".conversation-toolbox-menu button")].some(button=>button.textContent==="Lock now")).toBe(true);
    expect(host.querySelector(".undo-toast")).toBeNull();
  });
  it("unlocks an encrypted conversation through the in-app password dialog", async () => {
    const secured={...second,encrypted:true};
    vi.mocked(api.list).mockResolvedValue([first,secured]);
    vi.mocked(api.load).mockImplementation(async id=>{
      if(id==="second")throw new Error("Unlock this conversation first.");
      return structuredClone(first);
    });
    vi.mocked(api.unlock).mockRejectedValueOnce(new Error("Incorrect password")).mockResolvedValue(secured);
    await mount();
    await clickConversation("Second conversation");
    expect(host.querySelector('[role="dialog"][aria-label="Unlock conversation"]')).toBeNull();
    expect(host.querySelector(".locked-conversation h1")?.textContent).toBe("Conversation is locked");
    expect(host.querySelector(".locked-conversation p")?.textContent).toBe("Enter the password to view its messages.");
    expect([...host.querySelectorAll(".conversation-row")].find(row=>row.textContent?.includes("Second conversation"))?.querySelector('[aria-label="Locked conversation"]')).toBeTruthy();
    await act(async()=>host.querySelector<HTMLButtonElement>(".locked-conversation button")!.click());
    const dialog=host.querySelector<HTMLElement>('[role="dialog"][aria-label="Unlock conversation"]')!;
    expect(dialog).toBeTruthy();
    const input=dialog.querySelector<HTMLInputElement>('input[type="password"]')!;
    await act(async()=>{
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!.call(input,"secret");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(dialog.querySelector('[role="alert"]')?.textContent).toBe("Incorrect password");
    expect(host.querySelector('[role="dialog"][aria-label="Unlock conversation"]')).toBeTruthy();
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(api.unlock).toHaveBeenCalledWith("second","secret");
    expect(host.querySelector('[role="dialog"][aria-label="Unlock conversation"]')).toBeNull();
    expect(host.querySelector(".markdown")?.textContent).toContain("Body of Second conversation");
    expect([...host.querySelectorAll(".conversation-row")].find(row=>row.textContent?.includes("Second conversation"))?.querySelector('[aria-label="Unlocked conversation"]')).toBeTruthy();
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Conversation actions"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".conversation-toolbox-menu button")].find(button=>button.textContent==="Lock now")!.click());
    expect(host.querySelector(".locked-conversation h1")?.textContent).toBe("Conversation is locked");
    expect([...host.querySelectorAll(".conversation-row")].find(row=>row.textContent?.includes("Second conversation"))?.querySelector('[aria-label="Locked conversation"]')).toBeTruthy();
  });
  it("shows the locked screen without a password prompt on startup", async () => {
    const secured={...second,encrypted:true};
    localStorage.setItem("chatmark-active-conversation","second");
    vi.mocked(api.list).mockResolvedValue([first,secured]);
    await mount();
    expect(host.querySelector(".locked-conversation h1")?.textContent).toBe("Conversation is locked");
    expect(host.querySelector('[role="dialog"][aria-label="Unlock conversation"]')).toBeNull();
    expect(api.load).not.toHaveBeenCalledWith("second");
    expect([...host.querySelectorAll(".conversation-row")].find(row=>row.textContent?.includes("Second conversation"))?.querySelector('[aria-label="Locked conversation"]')).toBeTruthy();
  });
  it("creates an encrypted branch through an in-app dialog", async () => {
    const secured={...first,encrypted:true};
    const branch={...secured,id:"branch",title:first.messages[0].content,parent_conversation_id:first.id,forked_from_message_id:first.messages[0].id};
    vi.mocked(api.list).mockImplementation(async()=>vi.mocked(api.fork).mock.calls.length?[secured,branch]:[secured]);
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="branch"?branch:secured));
    vi.mocked(api.fork).mockResolvedValue(branch);
    vi.mocked(api.unlock).mockResolvedValue(secured);
    await mount();
    await unlockCurrentConversation();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].find(button=>button.textContent==="Branch")!.click());
    const dialog=host.querySelector<HTMLElement>('[role="dialog"][aria-label="Create branch"]')!;
    expect(dialog).toBeTruthy();
    expect(api.fork).not.toHaveBeenCalled();
    const [password,confirmation]=dialog.querySelectorAll<HTMLInputElement>('input[type="password"]');
    const enter=async(input:HTMLInputElement,value:string)=>act(async()=>{
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!.call(input,value);
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await enter(password,"secret");
    await enter(confirmation,"different");
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(dialog.querySelector('[role="alert"]')?.textContent).toBe("Passwords do not match.");
    expect(api.fork).not.toHaveBeenCalled();
    await enter(confirmation,"secret");
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(api.fork).toHaveBeenCalledWith("first",first.messages[0].id,"secret",true);
    expect(api.lock).toHaveBeenCalledWith("first");
    expect(host.querySelector('[role="dialog"][aria-label="Create branch"]')).toBeNull();
    expect(host.querySelector<HTMLInputElement>(".title-input")?.value).toBe(first.messages[0].content);
  });
  it("requires an explicit choice before creating an unencrypted branch", async () => {
    const secured={...first,encrypted:true};
    const branch={...first,id:"plain-branch",title:first.messages[0].content,parent_conversation_id:first.id,forked_from_message_id:first.messages[0].id};
    vi.mocked(api.list).mockImplementation(async()=>vi.mocked(api.fork).mock.calls.length?[secured,branch]:[secured]);
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="plain-branch"?branch:secured));
    vi.mocked(api.fork).mockResolvedValue(branch);
    vi.mocked(api.unlock).mockResolvedValue(secured);
    await mount();
    await unlockCurrentConversation();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].find(button=>button.textContent==="Branch")!.click());
    const dialog=host.querySelector<HTMLElement>('[role="dialog"][aria-label="Create branch"]')!;
    await act(async()=>dialog.querySelector<HTMLInputElement>('.branch-encryption-choice input')!.click());
    expect(dialog.querySelector(".branch-dialog-warning")?.textContent).toContain("readable on disk");
    expect(dialog.querySelectorAll('input[type="password"]')).toHaveLength(0);
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(api.fork).toHaveBeenCalledWith("first",first.messages[0].id,null,false);
  });
  it("keeps Branch and Regenerate without Other model or Alternative actions", async () => {
    const answered={...first,messages:[first.messages[0],{...first.messages[0],id:"answer",role:"assistant" as const,content:"An answer"}]};
    vi.mocked(api.load).mockResolvedValue(answered);
    await mount();
    const actions=[...host.querySelectorAll<HTMLButtonElement>(".message-assistant .message-actions button")].map(button=>button.textContent);
    expect(actions).toContain("Branch");
    expect(actions).toContain("Regenerate");
    expect(actions).not.toContain("Other model");
    expect(actions).not.toContain("Alternative");
  });
  it("creates a virtual conversation only when the first message is sent", async () => {
    let saved: Conversation = {...conversationFixture("created", "New conversation"), messages: []};
    vi.mocked(api.create).mockImplementation(async input => {
      saved = {...saved, title:input.title||"New conversation", default_provider:input.default_provider, default_model:input.default_model};
      return structuredClone(saved);
    });
    vi.mocked(api.save).mockImplementation(async value => {saved=structuredClone(value);return structuredClone(saved)});
    vi.mocked(api.append).mockImplementation(async (_id,message) => {
      saved={...saved,messages:[{...first.messages[0],id:"first-message",content:message.content}]};
      return structuredClone(saved);
    });
    vi.mocked(api.generate).mockImplementation(async () => structuredClone(saved));
    vi.mocked(api.list).mockImplementation(async () => [first,second,...(saved.messages.length?[saved]:[])]);
    vi.mocked(api.load).mockImplementation(async id => structuredClone(id==="created"?saved:id==="second"?second:first));
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="New conversation"]')!.click());
    expect(api.create).not.toHaveBeenCalled();
    await act(async () => {
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"First question");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async () => host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.create).toHaveBeenCalledOnce();
    expect(api.append).toHaveBeenCalledWith("created",expect.objectContaining({content:"First question"}));
    expect(host.querySelector<HTMLInputElement>(".title-input")?.value).toBe("First question");
  });
  it("keeps the last selected chat when an older load finishes later", async () => {
    await mount();
    const slow = deferred<Conversation>();
    const fast = deferred<Conversation>();
    vi.mocked(api.load).mockImplementation((id) =>
      id === "first" ? slow.promise : fast.promise,
    );
    await clickConversation("First conversation");
    await clickConversation("Second conversation");
    await act(async () => fast.resolve(second));
    await act(async () => slow.resolve(first));
    expect(host.querySelector(".markdown")?.textContent).toContain(
      "Body of Second conversation",
    );
    expect(localStorage.getItem("chatmark-active-conversation")).toBe("second");
  });
  it("keeps a reply running after switching chats and updates its sidebar indicator", async () => {
    const pending=deferred<Conversation>();
    const checkpoint={...first,messages:[...first.messages,{...first.messages[0],id:"partial-response",role:"assistant" as const,content:"Background reply",interrupted:true}]};
    let checkpointSaved=false;
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"&&checkpointSaved?checkpoint:id==="first"?first:second));
    vi.mocked(api.generate).mockReturnValue(pending.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.generate).toHaveBeenCalledWith("first");
    await clickConversation("Second conversation");
    expect(api.stop).not.toHaveBeenCalled();
    const firstRow=[...host.querySelectorAll<HTMLElement>(".conversation-row")].find(row=>row.textContent?.includes("First conversation"))!;
    const indicator=firstRow.querySelector('[aria-label="Generating response"]');
    expect(indicator).not.toBeNull();
    checkpointSaved=true;
    await act(async()=>{generationHarness.handler?.({conversation_id:"first",kind:"content",delta:"Background reply"})});
    expect(firstRow.querySelector('[aria-label="Generating response"]')).toBe(indicator);
    expect(host.querySelector<HTMLInputElement>(".title-input")?.value).toBe("Second conversation");
    expect(host.querySelector(".messages")?.textContent).toContain("Body of Second conversation");
    expect(host.querySelector(".messages")?.textContent).not.toContain("Background reply");
    await clickConversation("First conversation");
    expect(firstRow.querySelector('[aria-label="Generating response"]')).toBe(indicator);
    expect(host.querySelector(".messages")?.textContent).toContain("Background reply");
    expect(host.querySelectorAll(".message-assistant")).toHaveLength(1);
    await clickConversation("Second conversation");
    expect(firstRow.querySelector('[aria-label="Generating response"]')).toBe(indicator);
    await act(async()=>pending.resolve({...first,title:"Finished in background"}));
    expect(firstRow.querySelector('[aria-label="Generating response"]')).toBeNull();
    expect(host.querySelector<HTMLInputElement>(".title-input")?.value).toBe("Second conversation");
  });
  it("runs two chats at once and Stop only targets the selected chat", async () => {
    const firstReply=deferred<Conversation>();
    const secondReply=deferred<Conversation>();
    vi.mocked(api.generate).mockImplementation(id=>id==="first"?firstReply.promise:secondReply.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    await clickConversation("Second conversation");
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.generate).toHaveBeenCalledWith("first");
    expect(api.generate).toHaveBeenCalledWith("second");
    expect(host.querySelectorAll('[aria-label="Generating response"]')).toHaveLength(2);
    await act(async()=>{generationHarness.handler?.({conversation_id:"first",kind:"content",delta:"First stream"});generationHarness.handler?.({conversation_id:"second",kind:"content",delta:"Second stream"})});
    expect(host.querySelector(".messages")?.textContent).toContain("Second stream");
    expect(host.querySelector(".messages")?.textContent).not.toContain("First stream");
    await act(async()=>generationHarness.handler?.({conversation_id:"first",kind:"status",delta:"Restoring connection · 1/2"}));
    expect(host.querySelector(".messages")?.textContent).not.toContain("Restoring connection");
    await clickConversation("First conversation");
    expect(host.querySelector(".messages")?.textContent).toContain("First stream");
    expect(host.querySelector(".generation-activity")?.textContent).toContain("Restoring connection · 1/2");
    expect(host.querySelector(".markdown")?.textContent).not.toContain("Restoring connection");
    await act(async()=>generationHarness.handler?.({conversation_id:"first",kind:"status",delta:""}));
    expect(host.querySelector(".generation-activity")?.textContent).toBe("Generating response…");
    await act(async()=>{generationHarness.handler?.({conversation_id:"first",kind:"content-reset",delta:""});generationHarness.handler?.({conversation_id:"first",kind:"content",delta:"Completed answer"})});
    expect(host.querySelector(".messages")?.textContent).toContain("Completed answer");
    expect(host.querySelector(".messages")?.textContent).not.toContain("First stream");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Stop generation"]')!.click());
    expect(api.stop).toHaveBeenCalledWith("first");
    expect(api.stop).not.toHaveBeenCalledWith("second");
    await act(async()=>firstReply.resolve(first));
    expect(host.querySelectorAll('[aria-label="Generating response"]')).toHaveLength(1);
    await clickConversation("Second conversation");
    expect(host.querySelector(".messages")?.textContent).toContain("Second stream");
    await act(async()=>secondReply.resolve(second));
    expect(host.querySelectorAll('[aria-label="Generating response"]')).toHaveLength(0);
  });
  it("keeps an encrypted background reply unlocked until it finishes, then locks it", async () => {
    const encrypted={...first,encrypted:true};
    const pending=deferred<Conversation>();
    vi.mocked(api.list).mockResolvedValue([encrypted,second]);
    vi.mocked(api.unlock).mockResolvedValue(encrypted);
    vi.mocked(api.generate).mockReturnValue(pending.promise);
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?encrypted:second));
    await mount();
    await unlockCurrentConversation();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    await clickConversation("Second conversation");
    expect(api.stop).not.toHaveBeenCalled();
    expect(api.lock).not.toHaveBeenCalledWith("first");
    await act(async()=>pending.resolve(encrypted));
    expect(api.lock).toHaveBeenCalledWith("first");
  });
  it("does not duplicate a continued reply when returning to its running chat", async () => {
    const answered={...first,messages:[...first.messages,{...first.messages[0],id:"answer",role:"assistant" as const,content:"Original"}]};
    const checkpoint={...answered,messages:answered.messages.map(message=>message.id==="answer"?{...message,content:"Original more",interrupted:true}:message)};
    const pending=deferred<Conversation>();
    let checkpointSaved=false;
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?(checkpointSaved?checkpoint:answered):second));
    vi.mocked(api.continueReply).mockReturnValue(pending.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.continueReply).toHaveBeenCalledWith("first","answer");
    const activity:ToolActivity={conversation_id:"first",workspace_root:settingsFixture.workspace_root,message_id:"answer",call_id:"continue-file",name:"read_file",target:"notes.md",status:"started"};
    await act(async()=>toolHarness.handler?.(activity));
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="answer"] .tool-activity-panel')?.open).toBe(true);
    await clickConversation("Second conversation");
    checkpointSaved=true;
    await act(async()=>generationHarness.handler?.({conversation_id:"first",kind:"content",delta:" more"}));
    await clickConversation("First conversation");
    expect(host.querySelectorAll(".message-assistant")).toHaveLength(1);
    expect(host.querySelector(".message-assistant")?.textContent).toContain("Original more");
    expect(host.querySelector(".message-assistant")?.textContent).not.toContain("Original more more");
    await act(async()=>pending.resolve(checkpoint));
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="answer"] .tool-activity-panel')?.open).toBe(false);
  });
  it("does not start generation when Stop is pressed during preparation", async () => {
    const pending=deferred<Conversation>();
    vi.mocked(api.save).mockReturnValue(pending.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    await act(async()=>pending.resolve(first));
    expect(api.generate).not.toHaveBeenCalled();
  });
  it("shows a saved partial answer after generation fails", async () => {
    const partial=structuredClone(first);
    partial.messages.push({...partial.messages[0],id:"partial",role:"assistant",content:"Partial answer",interrupted:true,error:"Connection lost"});
    let generationStarted=false;
    vi.mocked(api.generate).mockImplementation(async()=>{generationStarted=true;throw new Error("Connection lost")});
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"&&generationStarted?partial:id==="second"?second:first));
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(host.querySelector(".messages")?.textContent).toContain("Partial answer");
    expect(api.load).toHaveBeenCalledWith("first");
  });
  it("collapses a long provider error and lets the user expand or dismiss it", async () => {
    const detail=`HTTP 404: ${"model-not-found/".repeat(80)}`;
    vi.mocked(api.generate).mockRejectedValue(new Error(detail));
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    const alert=host.querySelector<HTMLElement>('.toast[role="alert"]')!;
    expect(alert.textContent).toContain(detail);
    expect(alert.classList.contains("expanded")).toBe(false);
    const toggle=alert.querySelector<HTMLButtonElement>(".error-toast-toggle")!;
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    await act(async()=>toggle.click());
    expect(alert.classList.contains("expanded")).toBe(true);
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
    await act(async()=>toggle.click());
    expect(alert.classList.contains("expanded")).toBe(false);
    await act(async()=>alert.querySelector<HTMLButtonElement>('[aria-label="Dismiss error"]')!.click());
    expect(host.querySelector('.toast[role="alert"]')).toBeNull();
  });
  it("keeps Compact running when another chat is selected", async () => {
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"second-message",role:"assistant",content:"Response"});
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?source:second));
    const pending=deferred<Conversation>();
    vi.mocked(api.compact).mockReturnValue(pending.promise);
    await mount();
    const buttons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>buttons[0].click());
    await act(async()=>buttons[1].click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    expect(api.compact).toHaveBeenCalledOnce();
    await clickConversation("Second conversation");
    expect(api.stop).not.toHaveBeenCalled();
    expect([...host.querySelectorAll<HTMLElement>(".conversation-row")].find(row=>row.textContent?.includes("First conversation"))?.querySelector('[aria-label="Generating response"]')).not.toBeNull();
    await act(async()=>generationHarness.handler?.({conversation_id:"compact:first",kind:"content",delta:"Background summary"}));
    await clickConversation("First conversation");
    expect(host.querySelector(".message-summary")?.textContent).toContain("Background summary");
    expect(host.querySelector<HTMLButtonElement>(".composer-compact-submit")?.textContent).toBe("Stop");
    await clickConversation("Second conversation");
    await act(async()=>pending.resolve({...source,title:"Compacted in background"}));
    expect(host.querySelector<HTMLInputElement>(".title-input")?.value).toBe("Second conversation");
  });
  it("streams Compact as a Summary card with live speed and keeps the final speed", async () => {
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"second-message",role:"assistant",content:"Response"});
    const completed=structuredClone(source);
    completed.messages=[{
      ...source.messages[1],id:"summary-message",role:"summary",content:"Compact summary.",reasoning:"Short reasoning",
      source_message_ids:["first-message","second-message"],input_tokens:12,output_tokens:7,tokens_per_second:7.5,
    },...source.messages.map(message=>({...message,state:"compacted" as const}))];
    let finished=false;
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?(finished?completed:source):second));
    const pending=deferred<Conversation>();
    vi.mocked(api.compact).mockReturnValue(pending.promise);
    await mount();
    const buttons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>buttons[0].click());
    await act(async()=>buttons[1].click());
    expect(host.querySelector('[data-message-id="first-message"]')).not.toBeNull();
    expect(host.querySelector('[data-message-id="second-message"]')).not.toBeNull();
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    expect(host.querySelector('[data-message-id="compact-stream"]')?.textContent).toContain("Summary");
    expect(host.querySelector('[data-message-id="first-message"]')).toBeNull();
    expect(host.querySelector('[data-message-id="second-message"]')).toBeNull();
    await act(async()=>{generationHarness.handler?.({conversation_id:"compact:first",kind:"reasoning",delta:"Short reasoning"});generationHarness.handler?.({conversation_id:"compact:first",kind:"content",delta:"Compact "})});
    await act(async()=>{vi.advanceTimersByTime(1000);generationHarness.handler?.({conversation_id:"compact:first",kind:"content",delta:"summary."})});
    const preview=host.querySelector('[data-message-id="compact-stream"]');
    expect(preview?.textContent).toContain("Compact summary.");
    expect(preview?.textContent).toMatch(/\d+\.\d tok\/s/);
    finished=true;
    await act(async()=>pending.resolve(completed));
    expect(host.querySelector('[data-message-id="compact-stream"]')).toBeNull();
    expect(host.querySelector('[data-message-id="summary-message"]')?.textContent).toContain("7.5 tok/s");
    const inputCharacters=source.messages.reduce((sum,message)=>sum+[...message.content].length,0);
    expect(host.querySelector('[data-message-id="summary-message"] header')?.textContent).toContain(`${inputCharacters} → 16 chars`);
  });
  it("replaces rejected Compact text and reasoning before a quality retry", async () => {
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"second-message",role:"assistant",content:"Detailed response"});
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?source:second));
    const pending=deferred<Conversation>();
    vi.mocked(api.compact).mockReturnValue(pending.promise);
    await mount();
    const buttons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>buttons[0].click());
    await act(async()=>buttons[1].click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    await act(async()=>{
      generationHarness.handler?.({conversation_id:"compact:first",kind:"reasoning",delta:"Rejected reasoning"});
      generationHarness.handler?.({conversation_id:"compact:first",kind:"content",delta:"Rejected abstract"});
    });
    expect(host.querySelector('[data-message-id="compact-stream"]')?.textContent).toContain("Rejected abstract");
    await act(async()=>{
      generationHarness.handler?.({conversation_id:"compact:first",kind:"content-reset",delta:""});
      generationHarness.handler?.({conversation_id:"compact:first",kind:"reasoning-reset",delta:""});
      generationHarness.handler?.({conversation_id:"compact:first",kind:"content",delta:"Detailed handoff"});
    });
    const preview=host.querySelector('[data-message-id="compact-stream"]')?.textContent;
    expect(preview).toContain("Detailed handoff");
    expect(preview).not.toContain("Rejected");
    await act(async()=>pending.resolve(source));
  });
  it("restores the selected messages when Compact is stopped", async () => {
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"second-message",role:"assistant",content:"Response"});
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?source:second));
    const pending=deferred<Conversation>();
    vi.mocked(api.compact).mockReturnValue(pending.promise);
    await mount();
    const buttons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>buttons[0].click());
    await act(async()=>buttons[1].click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    expect(host.querySelector('[data-message-id="first-message"]')).toBeNull();
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    expect(api.stop).toHaveBeenCalledWith("compact:first");
    await act(async()=>pending.reject(new Error("Generation stopped")));
    expect(host.querySelector('[data-message-id="compact-stream"]')).toBeNull();
    expect(host.querySelector('[data-message-id="first-message"]')).not.toBeNull();
    expect(host.querySelector('[data-message-id="second-message"]')).not.toBeNull();
  });
  it("ignores late search results and late errors after a query changed", async () => {
    await mount();
    const old = deferred<ConversationMeta[]>();
    const current = deferred<ConversationMeta[]>();
    vi.mocked(api.search).mockImplementation((query) =>
      query === "old" ? old.promise : current.promise,
    );
    await search("old");
    await search("current");
    await act(async () => current.resolve([second]));
    await act(async () => old.resolve([first]));
    expect(host.querySelector(".conversation-tree")?.textContent).toContain(
      "Second conversation",
    );
    expect(host.querySelector(".conversation-tree")?.textContent).not.toContain(
      "First conversation",
    );
    const failed = deferred<ConversationMeta[]>();
    vi.mocked(api.search).mockReturnValue(failed.promise);
    await search("failing");
    await search("");
    await act(async () => failed.reject("stale error"));
    expect(host.querySelector(".toast")).toBeNull();
  });
  it("does not restore an old chat after switching workspace", async () => {
    await mount();
    const old = deferred<Conversation>();
    vi.mocked(api.load).mockImplementation((id) =>
      id === "second" ? old.promise : Promise.resolve(first),
    );
    await clickConversation("Second conversation");
    vi.mocked(api.switchWorkspace).mockResolvedValue({
      ...settingsFixture,
      workspace_root: "/workspace/two",
    });
    vi.mocked(api.list).mockResolvedValue([]);
    await act(async () => {
      const picker = host.querySelector<HTMLSelectElement>(
        '[aria-label="Workspace"]',
      )!;
      picker.value = "/workspace/two";
      picker.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await act(async () => old.resolve(second));
    expect(host.querySelector(".markdown")).toBeNull();
    expect(host.querySelector(".no-selection")).not.toBeNull();
    expect(localStorage.getItem("chatmark-active-conversation")).toBeNull();
  });
  it("ignores a completed reply from the previous workspace", async () => {
    const pending = deferred<Conversation>();
    vi.mocked(api.generate).mockReturnValue(pending.promise);
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')]
      .find(button => button.querySelector("strong")?.textContent === "Continue reply")!.click());
    await act(async () => host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.generate).toHaveBeenCalledWith("first");
    vi.mocked(api.switchWorkspace).mockResolvedValue({ ...settingsFixture, workspace_root: "/workspace/two" });
    vi.mocked(api.list).mockResolvedValue([]);
    await act(async () => {
      const picker = host.querySelector<HTMLSelectElement>('[aria-label="Workspace"]')!;
      picker.value = "/workspace/two";
      picker.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await act(async () => pending.resolve({ ...first, title: "Late reply from old workspace" }));
    expect(host.querySelector(".no-selection")).not.toBeNull();
    expect(host.querySelector(".messages")).toBeNull();
    expect(host.querySelectorAll('[aria-label="Generating response"]')).toHaveLength(0);
  });
  it("keeps the current workspace and conversation when switching fails", async () => {
    await mount();
    vi.mocked(api.switchWorkspace).mockRejectedValue(new Error("Workspace folder is unavailable"));
    await act(async()=>{
      const picker=host.querySelector<HTMLSelectElement>('[aria-label="Workspace"]')!;
      picker.value="/workspace/two";
      picker.dispatchEvent(new Event("change",{bubbles:true}));
    });
    expect(host.querySelector(".markdown")?.textContent).toContain(first.messages[0].content);
    expect(host.querySelector<HTMLSelectElement>('[aria-label="Workspace"]')?.value).toBe("/workspace/one");
    expect(host.querySelector(".toast")?.textContent).toContain("unavailable");
  });
  it("rolls back when the new workspace cannot be loaded", async () => {
    await mount();
    vi.mocked(api.switchWorkspace).mockImplementation(async path=>({...settingsFixture,workspace_root:path}));
    vi.mocked(api.list).mockRejectedValueOnce(new Error("Cannot read chats"));
    await act(async()=>{
      const picker=host.querySelector<HTMLSelectElement>('[aria-label="Workspace"]')!;
      picker.value="/workspace/two";
      picker.dispatchEvent(new Event("change",{bubbles:true}));
    });
    expect(api.switchWorkspace).toHaveBeenNthCalledWith(2,"/workspace/one");
    expect(host.querySelector(".conversation-row.active")?.textContent).toContain("First conversation");
    expect(host.querySelector(".toast")?.textContent).toContain("Cannot read chats");
  });
  it("restores the last conversation and folder for each workspace", async () => {
    localStorage.setItem("chatmark-workspace-state:%2Fworkspace%2Ftwo",JSON.stringify({activeId:"second",folder:"Projects",archive:false}));
    await mount();
    vi.mocked(api.switchWorkspace).mockResolvedValue({...settingsFixture,workspace_root:"/workspace/two"});
    await act(async()=>{
      const picker=host.querySelector<HTMLSelectElement>('[aria-label="Workspace"]')!;
      picker.value="/workspace/two";
      picker.dispatchEvent(new Event("change",{bubbles:true}));
    });
    expect(host.querySelector(".conversation-row.active")?.textContent).toContain("Second conversation");
    expect(JSON.parse(localStorage.getItem("chatmark-workspace-state:%2Fworkspace%2Fone")||"null")?.activeId).toBe("first");
  });
  it("manages workspaces without deleting their data", async () => {
    await mount();
    vi.mocked(api.forgetWorkspace).mockResolvedValue({...settingsFixture,workspace_roots:["/workspace/one"]});
    await act(async()=>host.querySelector<HTMLButtonElement>('[title="Manage workspaces"]')!.click());
    const dialog=host.querySelector<HTMLElement>(".workspace-manager")!;
    expect(dialog.textContent).toContain("/workspace/two");
    await act(async()=>{
      const row=[...dialog.querySelectorAll(".workspace-manager-row")].find(item=>item.textContent?.includes("/workspace/two"))!;
      [...row.querySelectorAll("button")].find(button=>button.textContent==="Remove")!.click();
    });
    expect(api.forgetWorkspace).toHaveBeenCalledWith("/workspace/two");
    expect(api.delete).not.toHaveBeenCalled();
  });
  it("creates a workspace through the dedicated action", async () => {
    await mount();
    vi.mocked(api.createWorkspace).mockResolvedValue({...settingsFixture,workspace_root:"/workspace/New"});
    vi.mocked(api.list).mockResolvedValue([]);
    await act(async()=>host.querySelector<HTMLButtonElement>('[title="Manage workspaces"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".modal-footer button")].find(button=>button.textContent==="Create Workspace…")!.click());
    const dialog=host.querySelector<HTMLElement>(".workspace-manager")!;
    const fields=dialog.querySelectorAll<HTMLInputElement>("input");
    await act(async()=>{
      for(const [input,value] of [[fields[0],"/workspace"],[fields[1],"New"]] as const){
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!.call(input,value);
        input.dispatchEvent(new Event("input",{bubbles:true}));
      }
    });
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".modal-footer button")].find(button=>button.textContent==="Create Workspace")!.click());
    expect(api.createWorkspace).toHaveBeenCalledWith("/workspace","New");
  });
  it("ignores old workspace search results even when the query stays the same", async () => {
    await mount();
    const old = deferred<ConversationMeta[]>();
    vi.mocked(api.search)
      .mockReturnValueOnce(old.promise)
      .mockResolvedValue([second]);
    await search("same-query");
    vi.mocked(api.switchWorkspace).mockResolvedValue({
      ...settingsFixture,
      workspace_root: "/workspace/two",
    });
    vi.mocked(api.list).mockResolvedValue([second]);
    await act(async () => {
      const picker = host.querySelector<HTMLSelectElement>(
        '[aria-label="Workspace"]',
      )!;
      picker.value = "/workspace/two";
      picker.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await act(async () => {
      vi.advanceTimersByTime(180);
    });
    await act(async () => old.resolve([first]));
    expect(host.querySelector(".conversation-tree")?.textContent).toContain(
      "Second conversation",
    );
    expect(host.querySelector(".conversation-tree")?.textContent).not.toContain(
      "First conversation",
    );
  });
  it("filters chats by a selected tag and deletes that tag from the workspace", async () => {
    vi.mocked(api.list).mockResolvedValue([
      { ...first, tags: ["Research"] },
      { ...second, tags: ["Work"] },
    ]);
    vi.mocked(api.deleteTag).mockResolvedValue([{ ...first, tags: [] }]);
    vi.stubGlobal("confirm", () => true);
    await mount();
    const filter = [...host.querySelectorAll<HTMLButtonElement>(".tag-filter")].find(button => button.textContent?.includes("Research"))!;
    await act(async () => filter.click());
    expect(host.querySelector<HTMLInputElement>(".search input")?.value).toBe("tag:Research");
    expect(filter.classList.contains("active")).toBe(true);
    expect(host.querySelector(".conversation-tree")?.textContent).toContain("First conversation");
    expect(host.querySelector(".conversation-tree")?.textContent).not.toContain("Second conversation");
    await act(async () => host.querySelector<HTMLButtonElement>(".tag-section-header button")!.click());
    const remove = [...host.querySelectorAll<HTMLButtonElement>(".tag-manager-row button")].find(button => button.parentElement?.textContent?.includes("Research"))!;
    await act(async () => remove.click());
    expect(api.deleteTag).toHaveBeenCalledWith("Research");
    expect(host.querySelector(".tag-filter")?.textContent).toContain("Work");
    expect(host.querySelector(".conversation-tree")?.textContent).toContain("Second conversation");
  });
  it("combines multiple selected tag buttons and keeps the search field in sync", async () => {
    const research={...conversationFixture("research", "Research only"),tags:["Research"],folder:"Projects"};
    const work={...conversationFixture("work", "Work only"),tags:["Work"],folder:"Work"};
    const both={...conversationFixture("both", "Both tags"),tags:["Research","Work"],folder:"Projects"};
    vi.mocked(api.list).mockResolvedValue([research,work,both]);
    vi.mocked(api.folders).mockResolvedValue([{path:"Projects",name:"Projects"},{path:"Work",name:"Work"}]);
    await mount();
    const button=(name:string)=>[...host.querySelectorAll<HTMLButtonElement>(".tag-filter")].find(item=>item.querySelector("span")?.textContent===name)!;
    await act(async()=>button("Research").click());
    expect(host.querySelector<HTMLInputElement>(".search input")?.value).toBe("tag:Research");
    await act(async()=>button("Work").click());
    expect(host.querySelector<HTMLInputElement>(".search input")?.value).toBe("tag:Research, Work");
    expect(button("Research").getAttribute("aria-pressed")).toBe("true");
    expect(button("Work").getAttribute("aria-pressed")).toBe("true");
    expect(host.querySelectorAll(".folder-row")).toHaveLength(1);
    await act(async()=>host.querySelector<HTMLButtonElement>(".folder-row .disclosure")!.click());
    expect(host.querySelector(".conversation-tree")?.textContent).toContain("Both tags");
    expect(host.querySelector(".conversation-tree")?.textContent).not.toContain("Research only");
    expect(host.querySelector(".conversation-tree")?.textContent).not.toContain("Work only");
    await act(async()=>button("Research").click());
    expect(host.querySelector<HTMLInputElement>(".search input")?.value).toBe("tag:Work");
    expect(button("Research").getAttribute("aria-pressed")).toBe("false");
    expect([...host.querySelectorAll(".folder-row")].map(row=>row.textContent?.trim())).toEqual(["Projects","Work"]);
    await search("TAG:work, research");
    expect(button("Research").getAttribute("aria-pressed")).toBe("true");
    expect(button("Work").getAttribute("aria-pressed")).toBe("true");
    expect(api.search).not.toHaveBeenCalled();
  });
  it("hides empty folders during tag filtering while keeping parents of matching chats", async () => {
    const nested = {...conversationFixture("nested", "Nested research"), folder:"Projects/Research", tags:["Research"]};
    const other = {...conversationFixture("other", "Other chat"), folder:"Other", tags:["Work"]};
    const pinned = {...conversationFixture("pinned", "Pinned research"), folder:"Pinned only", tags:["Research"], pinned:true};
    vi.mocked(api.list).mockResolvedValue([nested, other, pinned]);
    vi.mocked(api.folders).mockResolvedValue([
      {path:"Projects",name:"Projects"}, {path:"Projects/Research",name:"Research"},
      {path:"Other",name:"Other"}, {path:"Empty",name:"Empty"}, {path:"Pinned only",name:"Pinned only"},
    ]);
    await mount();
    const filter=[...host.querySelectorAll<HTMLButtonElement>(".tag-filter")].find(button=>button.textContent?.includes("Research"))!;
    await act(async()=>filter.click());
    const visibleFolders=()=>[...host.querySelectorAll<HTMLElement>(".folder-row")].map(row=>row.textContent?.trim());
    expect(visibleFolders()).toEqual(["Projects"]);
    expect(host.querySelector(".pinned-section")?.textContent).toContain("Pinned research");
    await act(async()=>host.querySelector<HTMLButtonElement>(".folder-row .disclosure")!.click());
    expect(visibleFolders()).toEqual(["Projects","Research"]);
    await search("TAG:research");
    expect(filter.classList.contains("active")).toBe(true);
    expect(visibleFolders()).toEqual(["Projects","Research"]);
    expect(host.querySelector(".conversation-tree")?.textContent).not.toContain("Other chat");
    expect(api.search).not.toHaveBeenCalled();
    await search("tag:missing");
    expect(host.querySelector(".folder-row")).toBeNull();
    expect(host.querySelector(".folder-root:not(.pinned-root)")).toBeNull();
    expect(host.querySelector(".empty-list")?.textContent).toBe("Nothing found");
    await act(async()=>filter.click());
    expect(host.querySelector<HTMLInputElement>(".search input")?.value).toBe("tag:Research");
    expect(filter.classList.contains("active")).toBe(true);
    await act(async()=>filter.click());
    expect(host.querySelector<HTMLInputElement>(".search input")?.value).toBe("");
    expect(visibleFolders()).toEqual(["Empty","Other","Pinned only","Projects"]);
  });
  it("hides empty folders during text search and restores them when search is cleared", async () => {
    const nested = {...conversationFixture("nested", "Nested research"), folder:"Projects/Research"};
    const other = {...conversationFixture("other", "Other chat"), folder:"Other"};
    vi.mocked(api.list).mockResolvedValue([nested, other]);
    vi.mocked(api.folders).mockResolvedValue([
      {path:"Projects",name:"Projects"}, {path:"Projects/Research",name:"Research"},
      {path:"Other",name:"Other"}, {path:"Empty",name:"Empty"},
    ]);
    vi.mocked(api.search).mockImplementation(async query => query === "research" ? [nested] : []);
    await mount();
    const visibleFolders=()=>[...host.querySelectorAll<HTMLElement>(".folder-row")].map(row=>row.textContent?.trim());
    await search("research");
    expect(visibleFolders()).toEqual(["Projects"]);
    await act(async()=>host.querySelector<HTMLButtonElement>(".folder-row .disclosure")!.click());
    expect(visibleFolders()).toEqual(["Projects","Research"]);
    await search("missing");
    expect(host.querySelector(".folder-row")).toBeNull();
    expect(host.querySelector(".folder-root:not(.pinned-root)")).toBeNull();
    expect(host.querySelector(".empty-list")?.textContent).toBe("Nothing found");
    await search("");
    expect(visibleFolders()).toEqual(["Empty","Other","Projects"]);
  });
  it("replaces the search shortcut with a clear button while searching", async () => {
    vi.mocked(api.search).mockResolvedValue([]);
    await mount();
    expect(host.querySelector(".search kbd")?.textContent).toBe("⌘K");
    expect(host.querySelector(".search-clear")).toBeNull();
    await search("example");
    expect(host.querySelector(".search kbd")).toBeNull();
    await act(async () => host.querySelector<HTMLButtonElement>('.search-clear[aria-label="Clear search"]')!.click());
    expect(host.querySelector<HTMLInputElement>(".search input")?.value).toBe("");
    expect(host.querySelector(".search kbd")?.textContent).toBe("⌘K");
    expect(host.querySelector(".search-clear")).toBeNull();
  });
  it("does not attach a draft tag when the tag editor is cancelled", async () => {
    await mount();
    const open = async () => {
      await act(async () => host.querySelector<HTMLButtonElement>('.top-actions button[aria-label="Edit Tags"]')!.click());
    };
    await open();
    const input = host.querySelector<HTMLInputElement>('input[aria-label="New or existing tag"]')!;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, "draft-tag");
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => host.querySelector<HTMLButtonElement>(".tag-editor-add button")!.click());
    expect(host.querySelector(".tag-pill")?.textContent).toContain("draft-tag");
    await act(async () => host.querySelector<HTMLButtonElement>(".modal-footer button")!.click());
    await open();
    expect(host.querySelector(".tag-pill")).toBeNull();
  });
  it("shows the selected conversation's tags beside its title", async () => {
    const taggedFirst = {...first, tags:["Research", "Ideas"]};
    const taggedSecond = {...second, tags:["Work"]};
    vi.mocked(api.list).mockResolvedValue([taggedFirst, taggedSecond]);
    vi.mocked(api.load).mockImplementation(async id => structuredClone(id === "second" ? taggedSecond : taggedFirst));
    await mount();
    expect([...host.querySelectorAll(".topbar-tag")].map(tag => tag.textContent)).toEqual(["Research", "Ideas"]);
    await clickConversation("Second conversation");
    expect([...host.querySelectorAll(".topbar-tag")].map(tag => tag.textContent)).toEqual(["Work"]);
  });
  it("exports from the conversation toolbox without opening details", async () => {
    vi.mocked(api.chooseExportFolder).mockResolvedValue("/export");
    vi.mocked(api.exportConversation).mockResolvedValue("/export/chat.md");
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Conversation actions"]')!.click());
    expect(host.querySelector('[role="dialog"][aria-label="Conversation details"]')).toBeNull();
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".conversation-toolbox-menu button")].find(button => button.textContent === "Export Conversation…")!.click());
    expect(api.exportConversation).toHaveBeenCalledWith("first", "/export", false);
  });
  it("saves tags from the dedicated editor opened through the toolbox", async () => {
    vi.mocked(api.save).mockImplementation(async value => {
      vi.mocked(api.load).mockResolvedValue(structuredClone(value));
      return value;
    });
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('.top-actions button[aria-label="Edit Tags"]')!.click());
    await act(async () => {
      const input = host.querySelector<HTMLInputElement>('input[aria-label="New or existing tag"]')!;
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, "Research");
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => host.querySelector<HTMLButtonElement>(".tag-editor-add button")!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".modal-footer button")].find(button => button.textContent === "Save")!.click());
    expect(api.save).toHaveBeenCalledWith(expect.objectContaining({id: "first", tags: ["Research"]}));
    expect(host.querySelector(".tag-editor")).toBeNull();
    expect(host.querySelector(".topbar-tag")?.textContent).toBe("Research");
  });
  it("edits tags on a sidebar conversation without switching the open conversation", async () => {
    await mount();
    const row=[...host.querySelectorAll<HTMLElement>(".conversation-row")].find(item=>item.textContent?.includes("Second conversation"))!;
    await act(async()=>row.dispatchEvent(new MouseEvent("contextmenu",{bubbles:true})));
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".context-menu button")].find(button=>button.textContent==="Edit Tags")!.click());
    await act(async()=>{
      const input=host.querySelector<HTMLInputElement>('input[aria-label="New or existing tag"]')!;
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!.call(input,"Sidebar tag");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async()=>host.querySelector<HTMLButtonElement>(".tag-editor-add button")!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".modal-footer button")].find(button=>button.textContent==="Save")!.click());
    expect(api.save).toHaveBeenCalledWith(expect.objectContaining({id:"second",tags:["Sidebar tag"]}));
    expect(host.querySelector(".title-input")?.getAttribute("value")).not.toBe("Second conversation");
  });
  it("shows the current parent title and opens an archived parent from a branch", async () => {
    const parent = { ...first, archived: true, title: "Original conversation", messages:[...first.messages,{...first.messages[0],id:"later",content:"Later message"}] };
    const branch = {
      ...second,
      title: "A different branch title",
      parent_conversation_id: parent.id,
      forked_from_message_id: first.messages[0].id,
      messages: structuredClone(first.messages),
    };
    localStorage.setItem("chatmark-active-conversation", branch.id);
    vi.mocked(api.list).mockResolvedValue([branch, parent]);
    vi.mocked(api.load).mockImplementation(async id => structuredClone(id === branch.id ? branch : parent));
    await mount();
    const messages=host.querySelector<HTMLElement>(".messages")!;
    messages.scrollTop=250;
    const rect=vi.spyOn(HTMLElement.prototype,"getBoundingClientRect").mockImplementation(function(this:HTMLElement){return {top:this.dataset.messageId===first.messages[0].id?160:this.classList.contains("messages")?40:0} as DOMRect});
    const source = host.querySelector<HTMLButtonElement>('.branch-source[aria-label="Open parent conversation: Original conversation"]')!;
    expect(source.textContent).toContain('From “Original conversation”');
    await act(async () => source.dispatchEvent(new MouseEvent("mouseenter", { bubbles: true })));
    // React's mouse-enter synthetic event is driven by mouseover.
    await act(async () => source.dispatchEvent(new MouseEvent("mouseover", { bubbles: true })));
    expect(source.title).toContain("Body of First conversation");
    await act(async () => source.click());
    expect(messages.scrollTop).toBe(354);
    rect.mockRestore();
    expect(host.querySelector(".sidebar-tabs button.active")?.textContent).toBe("Archive");
    expect(host.querySelector(".conversation-row.active")?.textContent).toContain("Original conversation");
  });
  it("jumps to the fork message from the branch header", async () => {
    const parent={...first,messages:[...first.messages,{...first.messages[0],id:"later",content:"Later message"}]};
    const branch={...second,parent_conversation_id:first.id,forked_from_message_id:first.messages[0].id};
    localStorage.setItem("chatmark-active-conversation",branch.id);
    vi.mocked(api.list).mockResolvedValue([parent,branch]);
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id===branch.id?branch:parent));
    await mount();
    const messages=host.querySelector<HTMLElement>(".messages")!;
    messages.scrollTop=150;
    const rect=vi.spyOn(HTMLElement.prototype,"getBoundingClientRect").mockImplementation(function(this:HTMLElement){return {top:this.dataset.messageId===first.messages[0].id?120:this.classList.contains("messages")?40:0} as DOMRect});
    await act(async()=>host.querySelector<HTMLButtonElement>(".conversation-meta button")!.click());
    expect(messages.scrollTop).toBe(214);
    rect.mockRestore();
  });
  it("labels a branch when its parent is unavailable", async () => {
    const orphan = { ...second, parent_conversation_id: "missing-parent", forked_from_message_id: second.messages[0].id };
    vi.mocked(api.list).mockResolvedValue([orphan]);
    vi.mocked(api.load).mockResolvedValue(orphan);
    await mount();
    expect(host.querySelector(".branch-source.unavailable")?.textContent).toContain("Parent conversation unavailable");
    expect(host.querySelector(".branch-source.unavailable button")).toBeNull();
  });
});
