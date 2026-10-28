// @vitest-environment jsdom
import { host, first, mount } from "./test/appHarness";
import { act } from "react";
import { expect, it, vi } from "vitest";
import { api } from "./api";
import type { Conversation } from "./model";

it.each(["toggle","remove"])("uses the saved revision after a permanent skill %s",async action=>{
  let stored:Conversation={...structuredClone(first),context:{...first.context,skill_ids:["architect"]}};
  vi.mocked(api.load).mockImplementation(async()=>structuredClone(stored));
  vi.mocked(api.skills).mockResolvedValue([{id:"architect",name:"Architect",description:"Design applications",content:"Design applications."}]);
  vi.mocked(api.save).mockImplementation(async value=>{
    if(value.updated_at!==stored.updated_at)throw new Error("Conversation changed on disk");
    stored={...value,updated_at:"2026-10-28T09:00:00Z"};
    return structuredClone(stored);
  });
  vi.mocked(api.generate).mockImplementation(async()=>structuredClone(stored));
  await mount();
  const selector=action==="toggle"?'[title="Use for next reply only"]':'[aria-label="Remove architect"]';
  await act(async()=>host.querySelector<HTMLButtonElement>(selector)!.click());
  expect(api.save).toHaveBeenCalledOnce();
  expect(stored.context.skill_ids).toEqual([]);
  await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
  await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".send-actions-menu button")].find(button=>button.textContent?.includes("Continue reply"))!.click());
  await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
  expect(vi.mocked(api.save).mock.calls[1][0].updated_at).toBe("2026-10-28T09:00:00Z");
  expect(api.generate).toHaveBeenCalledOnce();
  expect(host.querySelector(".toast")).toBeNull();
});
