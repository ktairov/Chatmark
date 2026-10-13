// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import type { ToolActivity } from "./api";
import type { Message } from "./model";
import { GenerationActivity } from "./GenerationActivity";
import { MessageCard } from "./ConversationMessage";
import { conversationFixture } from "./test/fixtures";

vi.mock("./MarkdownContent", () => ({MarkdownContent: ({children}: {children: string}) => <div>{children}</div>}));
let host: HTMLDivElement;
let root: Root;
const tool: ToolActivity = {call_id:"call",conversation_id:"chat",workspace_root:"/workspace",message_id:"message",name:"read_web_page",target:"https://example.com",status:"started"};
beforeEach(() => {
  Object.assign(globalThis, {IS_REACT_ACT_ENVIRONMENT: true});
  host = document.createElement("div");document.body.append(host);root = createRoot(host);
});
afterEach(async () => {await act(async () => root.unmount());host.remove();});

it.each([["read_web_page", "Reading page…"], ["read_file", "Reading file…"], ["web_search", "Searching the web…"], ["run_python", "Running Python…"], ["list_skills", "Discovering skills…"], ["load_skill", "Loading skill…"], ["search_memory","Searching memory…"], ["read_memory","Reading memory…"], ["write_memory","Saving memory…"], ["delete_memory","Deleting memory…"]])("animates while %s is executing", async (name, label) => {
  await act(async () => root.render(<GenerationActivity active tools={[{...tool, name}]}/>));
  expect(host.textContent).toBe(label);
  expect(host.querySelector('[aria-label="Response in progress"] .generation-indicator-arc')).not.toBeNull();
});

it("keeps animating after tools finish until response generation ends", async () => {
  const message: Message = {...conversationFixture("chat").messages[0], role:"assistant", content:"I will check the source."};
  const actions = {onEdit: vi.fn(), onDelete: vi.fn(), onFork: vi.fn()};
  await act(async () => root.render(<MessageCard message={message} streaming toolActivityActive toolActivity={[tool]} {...actions}/>));
  expect(host.querySelector(".generation-activity")?.textContent).toBe("Reading page…");
  const arc = host.querySelector(".generation-activity .generation-indicator-arc");
  const completed = {...tool, status:"completed" as const};
  await act(async () => root.render(<MessageCard message={message} streaming toolActivityActive toolActivity={[completed]} {...actions}/>));
  expect(host.querySelector(".generation-activity")?.textContent).toBe("Generating response…");
  expect(host.querySelector(".generation-activity .generation-indicator-arc")).toBe(arc);
  await act(async () => root.render(<MessageCard message={message} toolActivity={[completed]} {...actions}/>));
  expect(host.querySelector(".generation-activity")).toBeNull();
});

it("covers initial waiting and continuation on an existing message", async () => {
  const message: Message = {...conversationFixture("chat").messages[0], role:"assistant", content:"", reasoning:""};
  const actions = {onEdit: vi.fn(), onDelete: vi.fn(), onFork: vi.fn()};
  await act(async () => root.render(<MessageCard message={message} streaming {...actions}/>));
  expect(host.querySelector(".generation-activity")?.textContent).toBe("Generating response…");
  await act(async () => root.render(<MessageCard message={{...message, reasoning:"Checking evidence"}} streaming {...actions}/>));
  expect(host.querySelector(".generation-activity")?.textContent).toBe("Thinking…");
  await act(async () => root.render(<MessageCard message={{...message, content:"Existing reply"}} toolActivityActive toolActivity={[{...tool, status:"completed"}]} {...actions}/>));
  expect(host.querySelector(".generation-activity")?.textContent).toBe("Generating response…");
});

it("shows recovery status without replacing the partial answer or spinner", async () => {
  const message: Message = {...conversationFixture("chat").messages[0], role:"assistant", content:"Partial answer", reasoning:""};
  const actions = {onEdit:vi.fn(),onDelete:vi.fn(),onFork:vi.fn()};
  await act(async()=>root.render(<MessageCard message={message} streaming generationStatus="Restoring connection · 1/2" {...actions}/>));
  expect(host.querySelector(".markdown")?.textContent).toBe("Partial answer");
  expect(host.querySelector(".generation-activity")?.textContent).toBe("Restoring connection · 1/2");
  await act(async()=>root.render(<MessageCard message={message} streaming generationStatus="" {...actions}/>));
  expect(host.querySelector(".generation-activity")?.textContent).toBe("Generating response…");
});

it("places activity and token speed in the same footer during streaming and continuation", async () => {
  const message: Message = {...conversationFixture("chat").messages[0], role:"assistant", content:"Partial answer", tokens_per_second:19.8};
  const actions = {onEdit:vi.fn(),onDelete:vi.fn(),onFork:vi.fn()};
  for(const state of [{streaming:true},{toolActivityActive:true}]){
    await act(async()=>root.render(<MessageCard message={message} {...state} {...actions}/>));
    const footer=host.querySelector(".message-footer");
    expect(host.querySelector(".generation-activity")?.parentElement).toBe(footer);
    expect(host.querySelector(".generation-speed")?.parentElement).toBe(footer);
    expect(host.querySelector(".generation-speed")?.textContent).toBe("19.8 tok/s");
  }
  await act(async()=>root.render(<MessageCard message={message} {...actions}/>));
  expect(host.querySelector(".generation-activity")).toBeNull();
  expect(host.querySelector(".generation-speed")?.textContent).toBe("19.8 tok/s");
});

it("disappears after stopped or failed generation", async () => {
  for (const status of ["stopped", "failed"] as const) {
    await act(async () => root.render(<GenerationActivity active={false} tools={[{...tool, status}]}/>));
    expect(host.querySelector(".generation-indicator")).toBeNull();
  }
});
