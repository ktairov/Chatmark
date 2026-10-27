// @vitest-environment jsdom
import { host, root, recreateRoot, first, second, mount, clickConversation, search } from "./test/appHarness";
import { act } from "react";
import { describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { conversationFixture } from "./test/fixtures";

describe("application sidebar", () => {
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
    recreateRoot();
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
    expect(host.querySelector(".search kbd")?.textContent).toMatch(/(?:⌘|Ctrl) K/);
    expect(host.querySelector(".search-clear")).toBeNull();
    await search("example");
    expect(host.querySelector(".search kbd")).toBeNull();
    await act(async () => host.querySelector<HTMLButtonElement>('.search-clear[aria-label="Clear search"]')!.click());
    expect(host.querySelector<HTMLInputElement>(".search input")?.value).toBe("");
    expect(host.querySelector(".search kbd")?.textContent).toMatch(/(?:⌘|Ctrl) K/);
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
});
