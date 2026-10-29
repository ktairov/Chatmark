import { appearanceDefaults } from "../appearance";
import type { AppSettings, Conversation } from "../model";

export const settingsFixture: AppSettings = {
  ...appearanceDefaults,
  workspace_root: "/workspace/one",
  workspace_roots: ["/workspace/one", "/workspace/two"],
  default_provider: "ollama",
  default_model: "old-model",
  compact_prompt: "Summarize faithfully.",
  has_brave_search_key: false,
  providers: [
    {
      id: "ollama",
      name: "Ollama",
      kind: "ollama",
      base_url: "http://localhost:11434/v1",
      has_api_key: false,
      models: ["old-model"],
      default_model: "old-model",
      headers: {},
      timeout_seconds: 120,
      thinking_modes: ["off"],
      local: true,
    },
  ],
};

export function conversationFixture(id: string, title = id): Conversation {
  return {
    chatmark_version: 1,
    id,
    title,
    created_at: "2026-10-01T09:00:00Z",
    updated_at: "2026-10-01T09:00:00Z",
    archived: false,
    encrypted: false,
    thinking_mode: "off",
    tags: [],
    pinned: false,
    folder: "",
    attachment_count: 0,
    default_provider: "ollama",
    default_model: "old-model",
    system_prompt: "",
    context: {
      include_system_prompt: true,
      include_summaries: true,
      excluded_message_ids: [],
    },
    messages: [
      {
        id: `${id}-message`,
        role: "user",
        content: `Body of ${title}`,
        created_at: "2026-10-01T09:00:00Z",
        attachments: [],
        state: "active",
        interrupted: false,
        source_message_ids: [],
      },
    ],
  };
}

export function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: unknown) => void;
  const promise = new Promise<T>((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
}

export function versionedConversationStore(...initial: Conversation[]) {
  const stored = new Map(initial.map(conversation => [conversation.id, structuredClone(conversation)]));
  const load = async (id: string) => {
    const conversation = stored.get(id);
    if (!conversation) throw new Error("Conversation not found");
    return structuredClone(conversation);
  };
  const save = async (conversation: Conversation) => {
    const previous = await load(conversation.id);
    if (conversation.updated_at !== previous.updated_at) throw new Error("This conversation changed on disk. Reload it before saving your edits.");
    const saved = {...structuredClone(conversation), updated_at: new Date(Date.parse(previous.updated_at) + 1).toISOString()};
    stored.set(saved.id, saved);
    return structuredClone(saved);
  };
  return {load, save};
}
