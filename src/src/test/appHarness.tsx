// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import { api } from "../api";
import {
  conversationFixture,
  deferred,
  settingsFixture,
} from "./fixtures";
import type { Conversation, ConversationMeta } from "../model";
import type { ModelCatalog, ToolActivity } from "../api";

const menuHarness=vi.hoisted(()=>({handler:null as ((action:string)=>void)|null}));
const generationHarness=vi.hoisted(()=>({handler:null as ((event:{conversation_id:string;kind:"content"|"content-reset"|"reasoning"|"reasoning-reset"|"status";delta:string})=>void)|null}));
const toolHarness=vi.hoisted(()=>({handler:null as ((event:ToolActivity)=>void)|null}));

vi.mock("react-markdown", async importOriginal => {
  const actual = await importOriginal<typeof import("react-markdown")>();
  return import.meta.env.VITE_PROFILE_STREAMING ? { ...actual, default: vi.fn(actual.default) } : actual;
});

vi.mock("../api", () => ({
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

export let host: HTMLDivElement;
export let root: Root;
export const first = conversationFixture("first", "First conversation");
export const second = conversationFixture("second", "Second conversation");



export async function mount() {
  await act(async () => {
    root.render(<App />);
  });
}
export async function clickConversation(title: string) {
  const row = [...host.querySelectorAll(".conversation-row")].find((row) =>
    row.textContent?.includes(title),
  );
  expect(row).toBeDefined();
  await act(async () => {
    row!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
  });
}
export async function search(value: string) {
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
export async function unlockCurrentConversation(password = "source-password") {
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

export { menuHarness, generationHarness, toolHarness };
export function recreateRoot() { root = createRoot(host); }
