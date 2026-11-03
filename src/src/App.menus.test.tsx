// @vitest-environment jsdom
import { host, first, second, mount, menuHarness } from "./test/appHarness";
import { act } from "react";
import { describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { rememberThinkingMode } from "./modelThinkingPreferences";
import { settingsFixture, versionedConversationStore } from "./test/fixtures";

describe("application menus", () => {
  it("keeps shortcut recording focused when a stale search menu event arrives", async () => {
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Settings"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button=>button.textContent==="Keybindings")!.click());
    const record=host.querySelector<HTMLButtonElement>('[aria-label="Change shortcut for New conversation"]')!;
    await act(async()=>record.click());
    await act(async()=>menuHarness.handler?.("chatmark.search"));
    await act(async()=>vi.advanceTimersByTime(20));
    expect(document.activeElement).toBe(record);
    expect(record.textContent).toBe("Press shortcut…");
    expect(api.updateMenu).toHaveBeenLastCalledWith(expect.objectContaining({shortcuts_suspended:true,items:expect.objectContaining({"chatmark.search":{enabled:false}})}));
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
    await act(async()=>menuHarness.handler?.("chatmark.theme.toggle"));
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
    expect(host.querySelector('[role="dialog"][aria-label="Keyboard shortcuts"]')?.textContent).toContain("New conversation");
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
    const stored=versionedConversationStore(first,second);
    vi.mocked(api.load).mockImplementation(stored.load);
    vi.mocked(api.save).mockImplementation(stored.save);
    await mount();
    expect(host.querySelector(".top-actions")?.textContent).not.toContain("Undo");
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].find(button=>button.textContent==="Delete")!.click());
    expect(host.querySelector(".undo-toast")?.textContent).toContain("Undo");
    await act(async()=>host.querySelector<HTMLButtonElement>(".undo-toast button")!.click());
    expect(api.save).toHaveBeenLastCalledWith(expect.objectContaining({id:"first",messages:expect.arrayContaining([expect.objectContaining({state:"active"})])}));
    expect(host.querySelector(".undo-toast")).toBeNull();
    expect(host.querySelector(".error-toast")).toBeNull();
    expect((await stored.load(first.id)).messages[0].state).toBe("active");
  });

  it("undoes edited text using the latest persisted conversation revision",async()=>{
    const stored=versionedConversationStore(first,second);
    vi.mocked(api.load).mockImplementation(stored.load);
    vi.mocked(api.save).mockImplementation(stored.save);
    await mount();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].find(button=>button.textContent==="Edit")!.click());
    await act(async()=>{
      const input=host.querySelector<HTMLTextAreaElement>(".inline-message-editor textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"Edited text");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async()=>host.querySelector<HTMLButtonElement>(".inline-message-editor .primary")!.click());
    expect((await stored.load(first.id)).messages[0].content).toBe("Edited text");
    await act(async()=>host.querySelector<HTMLButtonElement>(".undo-toast button")!.click());
    expect((await stored.load(first.id)).messages[0].content).toBe(first.messages[0].content);
    expect(host.querySelector(".undo-toast")).toBeNull();
  });

  it("keeps external changes intact when Undo encounters a real revision conflict",async()=>{
    const stored=versionedConversationStore(first,second);
    vi.mocked(api.load).mockImplementation(stored.load);
    vi.mocked(api.save).mockImplementation(stored.save);
    await mount();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].find(button=>button.textContent==="Delete")!.click());
    await stored.save({...await stored.load(first.id),title:"External change"});
    await act(async()=>host.querySelector<HTMLButtonElement>(".undo-toast button")!.click());
    expect(host.textContent).toContain("changed on disk");
    expect(await stored.load(first.id)).toMatchObject({title:"External change",messages:[expect.objectContaining({state:"deleted"})]});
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

  it("does not save unchanged title or system prompt fields when they lose focus",async()=>{
    rememberThinkingMode(first.default_provider,first.default_model,"high");
    await mount();
    vi.mocked(api.save).mockClear();
    const title=host.querySelector<HTMLInputElement>("input.title-input")!;
    await act(async()=>title.focus());
    await act(async()=>title.blur());
    await act(async()=>menuHarness.handler?.("chatmark.conversation.system"));
    const prompt=host.querySelector<HTMLTextAreaElement>(".conversation-meta textarea")!;
    await act(async()=>prompt.focus());
    await act(async()=>prompt.blur());
    expect(api.save).not.toHaveBeenCalled();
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
    expect(theme.closest(".conversation-meta-row")?.querySelector("button")?.textContent).toBe("System prompt");
    expect(host.querySelector<HTMLElement>(".shell")!.style.colorScheme).toBe("light");
    await act(async () => theme.click());
    expect(theme.getAttribute("aria-label")).toBe("Switch to day mode");
    expect(host.querySelector<HTMLElement>(".shell")!.style.colorScheme).toBe("dark");
    await act(async () => menuHarness.handler?.("chatmark.theme.toggle"));
    expect(host.querySelector<HTMLElement>(".shell")!.style.colorScheme).toBe("light");
    await act(async () => menuHarness.handler?.("chatmark.theme.toggle"));
    expect(host.querySelector<HTMLElement>(".shell")!.style.colorScheme).toBe("dark");
    expect(api.saveSettings).not.toHaveBeenCalled();
  });

  it("follows sunset and sunrise after a temporary manual theme override", async () => {
    const media = Object.assign(new EventTarget(), { matches: false });
    vi.stubGlobal("matchMedia", () => media);
    vi.mocked(api.settings).mockResolvedValue({...structuredClone(settingsFixture), color_mode:"system"});
    await mount();
    const shell = () => host.querySelector<HTMLElement>(".shell")!;
    const systemTheme = async (dark:boolean) => {
      await act(async () => { media.matches=dark; media.dispatchEvent(new Event("change")); });
    };
    expect(shell().style.colorScheme).toBe("light");
    await act(async () => menuHarness.handler?.("chatmark.theme.toggle"));
    expect(shell().style.colorScheme).toBe("dark");
    await systemTheme(true);
    await systemTheme(false);
    expect(shell().style.colorScheme).toBe("light");
    await systemTheme(true);
    await act(async () => menuHarness.handler?.("chatmark.theme.toggle"));
    expect(shell().style.colorScheme).toBe("light");
    await systemTheme(false);
    await systemTheme(true);
    expect(shell().style.colorScheme).toBe("dark");
    expect(api.saveSettings).not.toHaveBeenCalled();
  });

  it("keeps Context at the right edge of the conversation tools", async () => {
    await mount();
    const actions = host.querySelector(".top-actions")!;
    expect(actions.lastElementChild?.textContent).toContain("Context");
    await act(async () => (actions.lastElementChild as HTMLButtonElement).click());
    expect(host.querySelector(".context-panel")).not.toBeNull();
  });

  it("regenerates an answer after excluding the previous version", async () => {
    const answered={...first,messages:[first.messages[0],{...first.messages[0],id:"answer",role:"assistant" as const,content:"An answer"}]};
    vi.mocked(api.load).mockResolvedValue(answered);
    await mount();
    const regenerate=[...host.querySelectorAll<HTMLButtonElement>(".message-assistant .message-actions button")].find(button=>button.textContent?.includes("Regenerate"))!;
    await act(async()=>regenerate.click());
    expect(api.save).toHaveBeenCalledWith(expect.objectContaining({messages:[answered.messages[0],expect.objectContaining({id:"answer",state:"excluded"})]}));
    expect(api.generate).toHaveBeenCalledExactlyOnceWith("first");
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
});
