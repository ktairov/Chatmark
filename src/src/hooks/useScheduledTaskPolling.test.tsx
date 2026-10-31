// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, it, vi } from "vitest";
import { api, type TaskView } from "../api";
import { deferred } from "../test/fixtures";
import { useScheduledTaskPolling } from "./useScheduledTaskPolling";

vi.mock("../api", () => ({ api: { tasks: vi.fn() } }));

const task: TaskView = {
  id: "task", name: "Daily report", conversation_id: "chat", prompt: "Find news",
  provider_id: "local", model: "test-model", thinking_mode: "auto", skill_ids: [],
  files_enabled: true, web_enabled: false, enabled: true,
  schedule: { frequency: "daily", time: "09:00", days: [] },
  created_at: "", updated_at: "", next_run: null, last_run: null,
  scheduler_registered: true,
};

it("discards a pending result after switching workspaces and removes polling on unmount", async () => {
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
  vi.useFakeTimers();
  vi.mocked(api.tasks).mockReset();
  const pending = deferred<TaskView[]>();
  vi.mocked(api.tasks).mockReturnValueOnce(pending.promise).mockResolvedValue([]);
  const onUpdate = vi.fn();
  const onError = vi.fn();
  const host = document.createElement("div");
  const root = createRoot(host);
  function Harness({ workspace }: { workspace: string }) {
    const { tasks } = useScheduledTaskPolling(workspace, onUpdate, onError);
    return <span>{tasks.map(item => item.name).join(",")}</span>;
  }
  try {
    await act(async () => root.render(<Harness workspace="/first" />));
    await act(async () => {
      window.dispatchEvent(new Event("focus"));
      vi.advanceTimersByTime(60_000);
    });
    expect(api.tasks).toHaveBeenCalledTimes(1);
    await act(async () => root.render(<Harness workspace="/second" />));
    await act(async () => pending.resolve([task]));
    expect(host.textContent).toBe("");
    expect(onUpdate).not.toHaveBeenCalled();
    expect(onError).not.toHaveBeenCalled();
  } finally {
    await act(async () => root.unmount());
    vi.advanceTimersByTime(60_000);
    window.dispatchEvent(new Event("focus"));
    expect(api.tasks).toHaveBeenCalledTimes(2);
    vi.useRealTimers();
  }
});

it("polls every 30 seconds and uses current callbacks for focus and explicit refreshes", async () => {
  vi.useFakeTimers();
  vi.mocked(api.tasks).mockReset().mockResolvedValueOnce([]).mockResolvedValue([task]);
  const oldUpdate = vi.fn();
  const newUpdate = vi.fn();
  const onError = vi.fn();
  const host = document.createElement("div");
  const root = createRoot(host);
  function Harness({ onUpdate }: { onUpdate: typeof oldUpdate }) {
    const { refreshTasks } = useScheduledTaskPolling("/first", onUpdate, onError);
    return <button onClick={refreshTasks}>Refresh</button>;
  }
  try {
    await act(async () => root.render(<Harness onUpdate={oldUpdate} />));
    await act(async () => root.render(<Harness onUpdate={newUpdate} />));
    expect(api.tasks).toHaveBeenCalledTimes(1);
    await act(async () => vi.advanceTimersByTime(29_999));
    expect(api.tasks).toHaveBeenCalledTimes(1);
    await act(async () => vi.advanceTimersByTime(1));
    expect(api.tasks).toHaveBeenCalledTimes(2);
    await act(async () => window.dispatchEvent(new Event("focus")));
    expect(api.tasks).toHaveBeenCalledTimes(3);
    await act(async () => host.querySelector("button")!.click());
    expect(api.tasks).toHaveBeenCalledTimes(4);
    expect(oldUpdate).not.toHaveBeenCalled();
    expect(newUpdate).toHaveBeenCalledWith([task], []);
    expect(onError).not.toHaveBeenCalled();
  } finally {
    await act(async () => root.unmount());
    vi.useRealTimers();
  }
});
