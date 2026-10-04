import type { Conversation, ThinkingMode } from "./model";

const storageKey = "chatmark-model-thinking-modes-v1";
const validModes = new Set<ThinkingMode>(["auto", "off", "on", "minimal", "low", "medium", "high", "xhigh", "max"]);

function preferences(): Record<string, unknown> {
  try {
    const stored = JSON.parse(localStorage.getItem(storageKey) || "{}");
    return stored && typeof stored === "object" && !Array.isArray(stored) ? stored : {};
  } catch {
    return {};
  }
}

function preferenceKey(providerId: string, model: string): string {
  return JSON.stringify([providerId, model]);
}

export function preferredThinkingMode(providerId: string | null | undefined, model: string | null | undefined): ThinkingMode | null {
  if (!providerId || !model) return null;
  const saved = preferences()[preferenceKey(providerId, model)];
  return typeof saved === "string" && validModes.has(saved as ThinkingMode) ? saved as ThinkingMode : null;
}

export function rememberThinkingMode(providerId: string | null | undefined, model: string | null | undefined, mode: string): void {
  if (!providerId || !model || !validModes.has(mode as ThinkingMode)) return;
  try {
    const next = preferences();
    next[preferenceKey(providerId, model)] = mode;
    localStorage.setItem(storageKey, JSON.stringify(next));
  } catch {
    // A disabled or full WebView storage must not prevent model selection.
  }
}

export function withPreferredThinkingMode(conversation: Conversation): Conversation {
  if (conversation.archived) return conversation;
  const mode = preferredThinkingMode(conversation.default_provider, conversation.default_model);
  return mode === null || mode === conversation.thinking_mode ? conversation : {...conversation, thinking_mode: mode};
}
