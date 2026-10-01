// @vitest-environment jsdom
import { act } from "react";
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
import type { ModelCatalog } from "./api";

vi.mock("./api", () => ({
  api: {
    settings: vi.fn(),
    list: vi.fn(),
    folders: vi.fn(),
    load: vi.fn(),
    search: vi.fn(),
    refreshOllamaModels: vi.fn(),
    providerModels: vi.fn(),
    deleteTag: vi.fn(),
    saveSettings: vi.fn(),
    switchWorkspace: vi.fn(),
  },
  events: {
    menu: async () => () => {},
    closeRequested: async () => () => {},
    exitRequested: async () => () => {},
    generationChunk: async () => () => {},
  },
}));

let host: HTMLDivElement;
let root: Root;
const first = conversationFixture("first", "First conversation");
const second = conversationFixture("second", "Second conversation");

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

beforeEach(() => {
  vi.resetAllMocks();
  vi.useFakeTimers();
  localStorage.clear();
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  vi.mocked(api.settings).mockResolvedValue(structuredClone(settingsFixture));
  vi.mocked(api.list).mockResolvedValue([first, second]);
  vi.mocked(api.folders).mockResolvedValue([]);
  vi.mocked(api.load).mockImplementation(async (id) =>
    structuredClone(id === "second" ? second : first),
  );
  vi.mocked(api.refreshOllamaModels).mockResolvedValue([]);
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
    expect(host.querySelector(".model-picker")?.textContent).toContain(
      "new-model",
    );
    expect(api.saveSettings).not.toHaveBeenCalled();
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
    expect(host.querySelector(".conversation-tree")?.textContent).toContain("First conversation");
    expect(host.querySelector(".conversation-tree")?.textContent).not.toContain("Second conversation");
    await act(async () => host.querySelector<HTMLButtonElement>(".tag-section-header button")!.click());
    const remove = [...host.querySelectorAll<HTMLButtonElement>(".tag-manager-row button")].find(button => button.parentElement?.textContent?.includes("Research"))!;
    await act(async () => remove.click());
    expect(api.deleteTag).toHaveBeenCalledWith("Research");
    expect(host.querySelector(".tag-filter")?.textContent).toContain("Work");
    expect(host.querySelector(".conversation-tree")?.textContent).toContain("Second conversation");
  });
  it("does not attach a draft tag when conversation details are cancelled", async () => {
    await mount();
    const open = () => host.querySelectorAll<HTMLButtonElement>(".top-actions .icon").item(2).click();
    await act(async () => open());
    const input = host.querySelector<HTMLInputElement>('input[aria-label="New or existing tag"]')!;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, "draft-tag");
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => host.querySelector<HTMLButtonElement>(".tag-editor-add button")!.click());
    expect(host.querySelector(".tag-pill")?.textContent).toContain("draft-tag");
    await act(async () => host.querySelector<HTMLButtonElement>(".modal-footer button")!.click());
    await act(async () => open());
    expect(host.querySelector(".tag-pill")).toBeNull();
  });
  it("shows the current parent title and opens an archived parent from a branch", async () => {
    const parent = { ...first, archived: true, title: "Original conversation" };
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
    const source = host.querySelector<HTMLButtonElement>('.branch-source[aria-label="Open parent conversation: Original conversation"]')!;
    expect(source.textContent).toContain('от «Original conversation»');
    await act(async () => source.dispatchEvent(new MouseEvent("mouseenter", { bubbles: true })));
    // React's mouse-enter synthetic event is driven by mouseover.
    await act(async () => source.dispatchEvent(new MouseEvent("mouseover", { bubbles: true })));
    expect(source.title).toContain("Body of First conversation");
    await act(async () => source.click());
    expect(host.querySelector(".sidebar-tabs button.active")?.textContent).toBe("Archive");
    expect(host.querySelector(".conversation-row.active")?.textContent).toContain("Original conversation");
  });
  it("labels a branch when its parent is unavailable", async () => {
    const orphan = { ...second, parent_conversation_id: "missing-parent", forked_from_message_id: second.messages[0].id };
    vi.mocked(api.list).mockResolvedValue([orphan]);
    vi.mocked(api.load).mockResolvedValue(orphan);
    await mount();
    expect(host.querySelector(".branch-source.unavailable")?.textContent).toContain("исходный разговор недоступен");
    expect(host.querySelector(".branch-source.unavailable button")).toBeNull();
  });
});
