// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from "vitest";
import { preferredThinkingMode, rememberThinkingMode, withPreferredThinkingMode } from "./modelThinkingPreferences";
import { conversationFixture } from "./test/fixtures";

beforeEach(() => localStorage.clear());

describe("model thinking preferences", () => {
  it("keeps modes separate for each provider and model", () => {
    rememberThinkingMode("ollama", "gemma", "low");
    rememberThinkingMode("ollama", "qwen", "high");
    rememberThinkingMode("openrouter", "gemma", "off");
    expect(preferredThinkingMode("ollama", "gemma")).toBe("low");
    expect(preferredThinkingMode("ollama", "qwen")).toBe("high");
    expect(preferredThinkingMode("openrouter", "gemma")).toBe("off");
    expect(preferredThinkingMode("openai", "gemma")).toBeNull();
  });

  it("ignores invalid storage and leaves archived conversations unchanged", () => {
    localStorage.setItem("chatmark-model-thinking-modes-v1", "broken json");
    expect(preferredThinkingMode("ollama", "old-model")).toBeNull();
    rememberThinkingMode("ollama", "old-model", "medium");
    rememberThinkingMode("ollama", "old-model", "invalid");
    const active = conversationFixture("active");
    expect(withPreferredThinkingMode(active).thinking_mode).toBe("medium");
    expect(withPreferredThinkingMode({...active, archived:true}).thinking_mode).toBe("off");
  });
});
