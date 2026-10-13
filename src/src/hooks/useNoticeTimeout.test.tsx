// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ErrorToast } from "../ErrorToast";
import { useNoticeTimeout } from "./useNoticeTimeout";

let host: HTMLDivElement;
let root: Root;
beforeEach(() => {
  vi.useFakeTimers();
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
  vi.useRealTimers();
});
function Notice({ notice, dismiss, persistent = false }: { notice: unknown; dismiss: () => void; persistent?: boolean }) {
  useNoticeTimeout(notice, dismiss, persistent);
  return null;
}
it("dismisses a regular notification after four seconds", async () => {
  const dismiss = vi.fn();
  await act(async () => root.render(<Notice notice="New result" dismiss={dismiss}/>));
  await act(async () => vi.advanceTimersByTime(3999));
  expect(dismiss).not.toHaveBeenCalled();
  await act(async () => vi.advanceTimersByTime(1));
  expect(dismiss).toHaveBeenCalledOnce();
});
it("restarts the timer for a replacement notice but not a new callback", async () => {
  const first = vi.fn(), second = vi.fn();
  await act(async () => root.render(<Notice notice="First" dismiss={first}/>));
  await act(async () => vi.advanceTimersByTime(3000));
  await act(async () => root.render(<Notice notice="Second" dismiss={second}/>));
  await act(async () => vi.advanceTimersByTime(3000));
  await act(async () => root.render(<Notice notice="Second" dismiss={() => second()}/>));
  await act(async () => vi.advanceTimersByTime(1000));
  expect(first).not.toHaveBeenCalled();
  expect(second).toHaveBeenCalledOnce();
});
it("keeps failed task notices until manually dismissed", async () => {
  const dismiss = vi.fn();
  await act(async () => root.render(<Notice notice="Run failed" dismiss={dismiss} persistent/>));
  await act(async () => vi.advanceTimersByTime(60000));
  expect(dismiss).not.toHaveBeenCalled();
});
it("cancels the timer when a notice is cleared", async () => {
  const dismiss = vi.fn();
  await act(async () => root.render(<Notice notice="New result" dismiss={dismiss}/>));
  await act(async () => root.render(<Notice notice={null} dismiss={dismiss}/>));
  await act(async () => vi.advanceTimersByTime(5000));
  expect(dismiss).not.toHaveBeenCalled();
});
it("leaves errors visible beyond the notification timeout", async () => {
  const dismiss = vi.fn();
  await act(async () => root.render(<ErrorToast message="Request failed" dismiss={dismiss}/>));
  await act(async () => vi.advanceTimersByTime(60000));
  expect(host.querySelector('[role="alert"]')?.textContent).toContain("Request failed");
  expect(dismiss).not.toHaveBeenCalled();
  await act(async () => host.querySelector<HTMLButtonElement>('[aria-label="Dismiss error"]')!.click());
  expect(dismiss).toHaveBeenCalledOnce();
});
