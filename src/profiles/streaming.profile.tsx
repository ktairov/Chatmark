// @vitest-environment jsdom
import { host, root, first, generationHarness } from "../src/test/appHarness";
import { act, Profiler } from "react";
import * as markdownModule from "react-markdown";
import { expect, it, vi } from "vitest";
import { App } from "../src/App";
import { api } from "../src/api";
import { deferred } from "../src/test/fixtures";
import type { Conversation } from "../src/model";

vi.mock("react-markdown", async importOriginal => {
  const actual = await importOriginal<typeof import("react-markdown")>();
  return { ...actual, default: vi.fn(actual.default) };
});

it("profiles streaming with sixty completed messages", async () => {
  vi.useRealTimers();
  const history = { ...first, messages: Array.from({ length: 60 }, (_, index) => ({
    ...first.messages[0], id: `history-${index}`, content: `Profile history ${index}\n\n**Completed text** with a [link](https://example.com).`,
  })) };
  vi.mocked(api.load).mockResolvedValue(history);
  const pending = deferred<Conversation>();
  vi.mocked(api.generate).mockReturnValue(pending.promise);
  const markdown = vi.mocked(markdownModule.default);
  const durations: number[] = [];
  try {
    await act(async () => root.render(<Profiler id="stream-profile" onRender={(_id, _phase, duration) => durations.push(duration)}><App /></Profiler>));
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')]
      .find(button => button.querySelector("strong")?.textContent === "Continue reply")!.click());
    await act(async () => host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    markdown.mockClear();
    durations.length = 0;
    for (let index = 0; index < 25; index++) {
      await act(async () => generationHarness.handler?.({ conversation_id: "first", kind: "content", delta: "Live response. " }));
    }
    const staticRenders = markdown.mock.calls.filter(([props]) => props.children?.startsWith("Profile history")).length;
    expect(staticRenders).toBe(0);
    expect(host.querySelector('[data-message-id="stream"]')?.textContent).toContain("Live response.");
    console.log("STREAM_PROFILE", JSON.stringify({ messages: 60, chunks: 25, static_markdown_renders: staticRenders, commits: durations.length, actual_duration_ms: durations.reduce((sum, value) => sum + value, 0) }));
    await act(async () => pending.resolve(history));
  } finally { markdown.mockClear(); }
});
