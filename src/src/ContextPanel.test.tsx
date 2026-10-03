// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ContextPanel } from "./ContextPanel";
import { api } from "./api";
import { conversationFixture, settingsFixture } from "./test/fixtures";

vi.mock("./api", () => ({ api: { modelContext: vi.fn() } }));

let host: HTMLDivElement;
let root: Root;
const conversation = conversationFixture("chat");
const provider = settingsFixture.providers[0];

async function render(manual?: number) {
  await act(async () => {
    root.render(<ContextPanel conversation={conversation} provider={{...provider, context_windows: manual ? {"old-model": manual} : {}}}
      generationActive={false} close={() => {}} toggleMessage={() => {}} persist={() => {}}/>);
  });
}

beforeEach(() => {
  vi.resetAllMocks();
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
});

describe("model context panel", () => {
  it("shows allocated Ollama context rather than the model capability or manual fallback", async () => {
    vi.mocked(api.modelContext).mockResolvedValue({allocated_context: 32768, model_limit: 262144});
    await render(4096);
    expect(api.modelContext).toHaveBeenCalledWith("ollama", "old-model");
    expect(host.querySelector(".context-stat strong")?.textContent).toMatch(/\/ 32,768$/);
    expect(host.querySelector(".context-limit-source")?.textContent).toContain("allocated by Ollama");
    expect(host.querySelector(".context-capability")?.textContent).toContain("262,144");
  });

  it("uses a manual fallback, then reports unknown without one", async () => {
    vi.mocked(api.modelContext).mockResolvedValue({allocated_context: null, model_limit: 262144});
    await render(4096);
    expect(host.querySelector(".context-stat strong")?.textContent).toMatch(/\/ 4,096$/);
    expect(host.querySelector(".context-limit-source")?.textContent).toContain("manual setting");
    await render();
    expect(host.querySelector(".context-stat strong")?.textContent).toMatch(/^\d[\d,]*$/);
    expect(host.querySelector(".context-stat")?.textContent).not.toContain("Unknown");
    expect(host.querySelector("progress")).toBeNull();
  });
});
