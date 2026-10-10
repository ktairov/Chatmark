// @vitest-environment jsdom
import { act, useState } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it } from "vitest";
import { ToolsToggle } from "./ToolsToggle";
let host:HTMLDivElement;let root:Root;
function Harness({disabled=false,hasKey=false}:{disabled?:boolean;hasKey?:boolean}) {
  const [enabled,setEnabled]=useState(false);
  return <ToolsToggle enabled={enabled} hasSearchKey={hasKey} disabled={disabled} onChange={setEnabled}/>;
}
beforeEach(()=>{Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});host=document.createElement("div");document.body.append(host);root=createRoot(host)});
afterEach(async()=>{await act(async()=>root.unmount());host.remove()});
it("toggles all tools directly from a single globe icon without a menu",async()=>{
  await act(async()=>root.render(<Harness/>));
  const button=host.querySelector<HTMLButtonElement>('[aria-label="Tools"]')!;
  expect(host.querySelectorAll("button")).toHaveLength(1);
  expect(button.querySelector(".lucide-earth")).not.toBeNull();
  expect(button.getAttribute("aria-pressed")).toBe("false");
  await act(async()=>button.click());
  expect(button.getAttribute("aria-pressed")).toBe("true");
  expect(button.classList.contains("active")).toBe(true);
  expect(host.querySelector('[role="menu"]')).toBeNull();
  await act(async()=>button.click());
  expect(button.getAttribute("aria-pressed")).toBe("false");
});
it("explains the Brave key requirement without blocking the other tools",async()=>{
  await act(async()=>root.render(<Harness/>));
  const button=host.querySelector<HTMLButtonElement>("button")!;
  expect(button.title).toContain("add a Brave key");
  expect(button.disabled).toBe(false);
  await act(async()=>root.render(<Harness hasKey/>));
  expect(button.title).toContain("including web search");
});
it("does not toggle while disabled",async()=>{
  await act(async()=>root.render(<Harness disabled/>));
  const button=host.querySelector<HTMLButtonElement>("button")!;
  await act(async()=>button.click());
  expect(button.disabled).toBe(true);
  expect(button.getAttribute("aria-pressed")).toBe("false");
});
