import type { Conversation, ConversationMeta, AppSettings } from "./model";
import type { TaskView } from "./api";
import { resolveLanguage, translate } from "./i18n";

export type MenuAction =
  | "chatmark.new-conversation" | "chatmark.new-folder" | "chatmark.import" | "chatmark.export"
  | "chatmark.settings" | "chatmark.search" | "chatmark.archive" | "chatmark.quit"
  | "chatmark.workspace.open" | "chatmark.workspace.manage" | "chatmark.workspace.reveal"
  | `chatmark.workspace.recent:${string}`
  | "chatmark.conversation.rename" | "chatmark.conversation.tags" | "chatmark.conversation.move"
  | "chatmark.conversation.pin" | "chatmark.conversation.encrypt" | "chatmark.conversation.password"
  | "chatmark.conversation.decrypt" | "chatmark.conversation.trash" | "chatmark.conversation.system"
  | "chatmark.task.schedule" | "chatmark.task.edit" | "chatmark.task.run" | "chatmark.task.stop"
  | "chatmark.task.toggle" | "chatmark.task.remove"
  | "chatmark.view.conversations" | "chatmark.view.archive" | "chatmark.view.tasks"
  | "chatmark.toggle-sidebar" | "chatmark.toggle-context"
  | "chatmark.theme.day" | "chatmark.theme.night" | "chatmark.theme.settings"
  | "chatmark.help.shortcuts" | "chatmark.help.skills" | "chatmark.help.instructions";

export type NativeMenuState = { language?:string;items: Record<string, { enabled: boolean; text?: string }>; recent_workspaces: string[]; workspace_switch_enabled: boolean; keybindings?:Record<string,string>; shortcuts_suspended?:boolean };

export function appMenuState({ settings, conversation, locked, task, busy, conversationRunning, workspaceRunning, sidebarOpen, contextOpen, systemOpen, tasksView, workspaceAvailable=true }: {
  settings: AppSettings | null; conversation: Conversation | null; locked: ConversationMeta | null;
  task: TaskView | undefined; busy: boolean; conversationRunning: boolean; workspaceRunning: boolean;
  sidebarOpen: boolean; contextOpen: boolean; systemOpen: boolean; tasksView: boolean;
  workspaceAvailable?: boolean;
}): NativeMenuState {
  const items: NativeMenuState["items"] = {};
  const language=resolveLanguage(settings?.language||"system");
  const item = (id: MenuAction, enabled: boolean, text?: string) => { items[id] = { enabled, ...(text ? { text:translate(text,language) } : {}) }; };
  const ready = !!settings && !busy;
  const workspaceReady = ready && workspaceAvailable;
  const selected = tasksView || !workspaceAvailable ? null : conversation || locked;
  const loaded = workspaceAvailable && !tasksView && !!conversation;
  const editable = ready && loaded && !conversationRunning && !conversation?.archived;
  const mutable = ready && !!selected && !conversationRunning;
  const taskRunning = task?.last_run?.status === "running" || task?.last_run?.status === "queued";
  const taskIdle = workspaceReady && !!task && !taskRunning;
  item("chatmark.new-conversation", workspaceReady);
  item("chatmark.new-folder", workspaceReady);
  item("chatmark.import", workspaceReady && !workspaceRunning);
  item("chatmark.export", ready && loaded && !conversation?.archived);
  item("chatmark.settings", ready);
  item("chatmark.workspace.open", ready && !workspaceRunning);
  item("chatmark.workspace.manage", ready && !workspaceRunning);
  item("chatmark.workspace.reveal", workspaceReady);
  item("chatmark.search", workspaceReady);
  item("chatmark.archive", mutable, selected?.archived ? "Restore Conversation" : "Archive Conversation");
  item("chatmark.conversation.rename", editable);
  item("chatmark.conversation.tags", editable);
  item("chatmark.conversation.move", editable);
  item("chatmark.conversation.pin", editable, selected?.pinned ? "Unpin Conversation" : "Pin Conversation");
  item("chatmark.conversation.encrypt", ready && loaded && !conversationRunning && (!conversation?.archived || !!conversation?.encrypted), selected?.encrypted ? "Lock Conversation" : "Encrypt Conversation…");
  item("chatmark.conversation.password", editable && !!conversation?.encrypted);
  item("chatmark.conversation.decrypt", editable && !!conversation?.encrypted);
  item("chatmark.conversation.trash", mutable);
  item("chatmark.conversation.system", ready && loaded, systemOpen ? "Hide System Prompt" : "Show System Prompt");
  item("chatmark.toggle-context", ready && loaded, contextOpen ? "Hide Context Panel" : "Show Context Panel");
  item("chatmark.task.schedule", editable && !conversation?.encrypted && !!conversation?.default_provider && !!conversation?.default_model);
  item("chatmark.task.edit", taskIdle);
  item("chatmark.task.run", taskIdle);
  item("chatmark.task.stop", workspaceReady && !!task && !!taskRunning);
  item("chatmark.task.toggle", taskIdle, task?.enabled === false ? "Resume Schedule" : "Pause Schedule");
  item("chatmark.task.remove", taskIdle);
  item("chatmark.toggle-sidebar", true, sidebarOpen ? "Hide Sidebar" : "Show Sidebar");
  for (const id of ["chatmark.view.conversations", "chatmark.view.archive", "chatmark.view.tasks"] as const) item(id, workspaceReady);
  item("chatmark.help.skills", workspaceReady && !workspaceRunning);
  item("chatmark.help.instructions", workspaceReady && !workspaceRunning);
  item("chatmark.help.shortcuts", !busy);
  for (const id of ["chatmark.theme.day", "chatmark.theme.night", "chatmark.theme.settings", "chatmark.quit"] as const) item(id, true);
  return { language,items, keybindings:settings?.keybindings || {}, shortcuts_suspended:busy, recent_workspaces: (settings?.workspace_roots || []).filter(root => root !== settings?.workspace_root), workspace_switch_enabled: ready && !workspaceRunning };
}

export function menuActionEnabled(action: MenuAction, state: NativeMenuState): boolean {
  if (action.startsWith("chatmark.workspace.recent:")) return state.workspace_switch_enabled && state.recent_workspaces.includes(action.slice("chatmark.workspace.recent:".length));
  return state.items[action]?.enabled === true;
}
