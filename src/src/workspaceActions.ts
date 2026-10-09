import { api } from "./api";
import type { AppSettings, Conversation, ConversationMeta, FolderEntry } from "./model";
import { readWorkspaceState } from "./workspaceState";

export type WorkspaceSnapshot = {
  settings: AppSettings;
  conversations: ConversationMeta[];
  folders: FolderEntry[];
  active: ConversationMeta | null;
  loaded: Conversation | null;
  selectedFolder: string;
  archiveView: boolean;
};

async function loadWorkspaceSnapshot(settings: AppSettings): Promise<WorkspaceSnapshot> {
  const [conversations, folders] = await Promise.all([api.list(), api.folders()]);
  const saved = readWorkspaceState(settings.workspace_root);
  const active = conversations.find(item => item.id === saved.activeId)
    || conversations.find(item => !item.archived)
    || null;
  const loaded = active && !active.encrypted ? await api.load(active.id) : null;
  return {
    settings,
    conversations,
    folders,
    active,
    loaded,
    selectedFolder: folders.some(folder => folder.path === saved.folder) ? saved.folder : "",
    archiveView: saved.archive,
  };
}

async function changeWorkspace(
  previousRoot: string | undefined,
  change: () => Promise<AppSettings>,
): Promise<WorkspaceSnapshot> {
  const settings = await change();
  try {
    return await loadWorkspaceSnapshot(settings);
  } catch (error) {
    if (previousRoot) await api.switchWorkspace(previousRoot).catch(() => {});
    throw error;
  }
}

export function switchWorkspaceSnapshot(path: string, previousRoot: string | undefined): Promise<WorkspaceSnapshot> {
  return changeWorkspace(previousRoot, () => api.switchWorkspace(path));
}

export function createWorkspaceSnapshot(parent: string, name: string, previousRoot: string | undefined): Promise<WorkspaceSnapshot> {
  return changeWorkspace(previousRoot, () => api.createWorkspace(parent, name));
}
