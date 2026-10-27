import { describe, expect, it } from "vitest";
import { appMenuState, menuActionEnabled } from "./appMenu";
import { conversationFixture, settingsFixture } from "./test/fixtures";
import type { TaskView } from "./api";

const base = {
  settings: settingsFixture, conversation: conversationFixture("first"), locked: null, task: undefined,
  busy: false, conversationRunning: false, workspaceRunning: false,
  sidebarOpen: true, contextOpen: false, systemOpen: false, tasksView: false,
};
const task: TaskView = {
  id:"schedule",name:"Daily report",conversation_id:"first",prompt:"Find new articles",provider_id:"local",model:"model",
  thinking_mode:null,skill_ids:[],files_enabled:true,web_enabled:true,enabled:true,
  schedule:{frequency:"daily",time:"09:00",days:[1]},created_at:"",updated_at:"",next_run:null,last_run:null,scheduler_registered:true,
};

describe("native menu state", () => {
  it("disables selection-dependent commands without a conversation or task", () => {
    const state = appMenuState({...base, conversation:null});
    for (const id of ["chatmark.export", "chatmark.archive", "chatmark.conversation.rename", "chatmark.conversation.trash", "chatmark.toggle-context", "chatmark.task.run", "chatmark.task.stop"] as const) expect(menuActionEnabled(id, state)).toBe(false);
    expect(menuActionEnabled("chatmark.new-conversation",state)).toBe(true);
  });
  it("uses explicit restore, unpin, lock and hide labels", () => {
    const state=appMenuState({...base,conversation:{...base.conversation,archived:true,pinned:true,encrypted:true},contextOpen:true,systemOpen:true,sidebarOpen:false});
    expect(state.items["chatmark.archive"].text).toBe("Restore Conversation");
    expect(state.items["chatmark.conversation.pin"].text).toBe("Unpin Conversation");
    expect(state.items["chatmark.conversation.encrypt"].text).toBe("Lock Conversation");
    expect(state.items["chatmark.toggle-context"].text).toBe("Hide Context Panel");
    expect(state.items["chatmark.conversation.system"].text).toBe("Hide System Prompt");
    expect(state.items["chatmark.toggle-sidebar"].text).toBe("Show Sidebar");
    expect(menuActionEnabled("chatmark.conversation.rename",state)).toBe(false);
  });
  it("allows archiving a locked conversation without exposing loaded-body commands", () => {
    const state=appMenuState({...base,conversation:null,locked:{...base.conversation,encrypted:true}});
    expect(menuActionEnabled("chatmark.archive",state)).toBe(true);
    expect(menuActionEnabled("chatmark.conversation.trash",state)).toBe(true);
    expect(menuActionEnabled("chatmark.export",state)).toBe(false);
    expect(menuActionEnabled("chatmark.conversation.password",state)).toBe(false);
  });
  it("blocks conversation mutations and workspace changes during generation", () => {
    const state=appMenuState({...base,conversationRunning:true,workspaceRunning:true});
    for (const id of ["chatmark.archive", "chatmark.conversation.rename", "chatmark.conversation.encrypt", "chatmark.task.schedule", "chatmark.workspace.open", "chatmark.import"] as const) expect(menuActionEnabled(id,state)).toBe(false);
    expect(menuActionEnabled("chatmark.new-conversation",state)).toBe(true);
  });
  it("routes task actions only to the selected task, not the hidden conversation", () => {
    const state=appMenuState({...base,tasksView:true,task});
    expect(menuActionEnabled("chatmark.conversation.trash",state)).toBe(false);
    expect(menuActionEnabled("chatmark.task.schedule",state)).toBe(false);
    expect(menuActionEnabled("chatmark.task.run",state)).toBe(true);
    expect(menuActionEnabled("chatmark.task.remove",state)).toBe(true);
    expect(menuActionEnabled("chatmark.task.stop",state)).toBe(false);
    expect(appMenuState({...base,tasksView:true,task:{...task,enabled:false}}).items["chatmark.task.toggle"].text).toBe("Resume Schedule");
  });
  it.each(["running", "queued"] as const)("offers stop instead of edit, run or removal for a %s task", status => {
    const state=appMenuState({...base,tasksView:true,task:{...task,last_run:{id:"run",started_at:"",finished_at:null,status,error:null}}});
    expect(menuActionEnabled("chatmark.task.stop",state)).toBe(true);
    for (const id of ["chatmark.task.edit", "chatmark.task.run", "chatmark.task.toggle", "chatmark.task.remove"] as const) expect(menuActionEnabled(id,state)).toBe(false);
  });
  it("only accepts configured recent workspaces and disables them while operations run", () => {
    const state=appMenuState({...base,settings:{...settingsFixture,workspace_roots:[settingsFixture.workspace_root,"/other notes"]}});
    expect(state.recent_workspaces).toEqual(["/other notes"]);
    expect(menuActionEnabled("chatmark.workspace.recent:/other notes",state)).toBe(true);
    expect(menuActionEnabled("chatmark.workspace.recent:/unknown",state)).toBe(false);
    expect(menuActionEnabled("chatmark.workspace.recent:/other notes",appMenuState({...base,settings:{...settingsFixture,workspace_roots:["/other notes"]},workspaceRunning:true}))).toBe(false);
  });
  it("blocks selection changes while a dialog or operation is pending", () => {
    const state=appMenuState({...base,busy:true});
    for (const id of ["chatmark.new-conversation","chatmark.search","chatmark.workspace.open","chatmark.conversation.rename","chatmark.view.tasks","chatmark.help.shortcuts"] as const) expect(menuActionEnabled(id,state)).toBe(false);
  });
});
