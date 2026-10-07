// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, it, vi } from "vitest";
import { GenerationIndicator } from "./GenerationIndicator";

it("keeps one rotation alive across rerenders and cancels it on unmount", async () => {
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
  const host = document.createElement("div");
  document.body.append(host);
  const root = createRoot(host);
  const cancel = vi.fn();
  const animation = { currentTime: null as number | null, cancel };
  const animate = vi.fn(() => animation);
  const previous = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "animate");
  Object.defineProperty(HTMLElement.prototype, "animate", { configurable: true, value: animate });

  try {
    await act(async () => root.render(<GenerationIndicator/>));
    const indicator = host.querySelector('[aria-label="Generating response"]');
    expect(animate).toHaveBeenCalledTimes(1);
    expect(animation.currentTime).toBeGreaterThanOrEqual(0);
    expect(animation.currentTime).toBeLessThan(850);

    await act(async () => root.render(<GenerationIndicator/>));
    expect(host.querySelector('[aria-label="Generating response"]')).toBe(indicator);
    expect(animate).toHaveBeenCalledTimes(1);
  } finally {
    await act(async () => root.unmount());
    host.remove();
    if (previous) Object.defineProperty(HTMLElement.prototype, "animate", previous);
    else Reflect.deleteProperty(HTMLElement.prototype, "animate");
  }
  expect(cancel).toHaveBeenCalledTimes(1);
});
