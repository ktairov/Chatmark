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
