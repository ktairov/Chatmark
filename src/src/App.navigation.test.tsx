// @vitest-environment jsdom
import { host, first, second, mount, clickConversation, search } from "./test/appHarness";
import { act } from "react";
import { describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { conversationFixture, deferred, settingsFixture } from "./test/fixtures";
import type { Conversation, ConversationMeta } from "./model";

describe("application navigation", () => {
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
