// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, it, vi } from "vitest";
import { ThinkingPicker } from "./ThinkingPicker";
import { I18nProvider } from "./i18n";

it("labels xhigh as xHigh in both languages while keeping the provider value unchanged",async()=>{
  Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});
  const host=document.createElement("div");const root=createRoot(host);const changed=vi.fn();
  try {
    for(const language of ["en","ru"] as const){
      await act(async()=>root.render(<I18nProvider language={language}><ThinkingPicker mode="xhigh" modes={["high","xhigh"]} onChange={changed}/></I18nProvider>));
      const trigger=host.querySelector<HTMLButtonElement>(".thinking-picker")!;
      expect(trigger.textContent).toContain("xHigh");
      await act(async()=>trigger.click());
      const option=host.querySelectorAll<HTMLButtonElement>('[role="option"]')[1];
      expect(option.textContent).toBe("xHigh");
      await act(async()=>option.click());
      expect(changed).toHaveBeenLastCalledWith("xhigh");
    }
  } finally { await act(async()=>root.unmount()); }
});
