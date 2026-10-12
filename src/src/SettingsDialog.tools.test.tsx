// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { describe, expect, it, vi } from "vitest";
import { SettingsDialog } from "./SettingsDialog";
import type { SettingsInput } from "./model";
import { settingsFixture } from "./test/fixtures";

function mount(hasKey:boolean){
  const host=document.createElement("div");
  const root=createRoot(host);
  const save=vi.fn<(value:SettingsInput)=>void>();
  const settings={...settingsFixture,has_brave_search_key:hasKey,brave_search_key_hint:hasKey?"••••1234":null};
  return {host,root,save,settings};
}

describe("Tools settings",()=>{
  it("lists tools and allows a saved Brave key to be removed or restored before saving",async()=>{
    const {host,root,save,settings}=mount(true);
    try{
      await act(async()=>root.render(<SettingsDialog value={settings} availableModels={{}} preview={vi.fn()} save={save} close={vi.fn()} manageWorkspaces={vi.fn()} onSkillsChanged={vi.fn()}/>));
      await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button=>button.textContent==="Tools")!.click());
      expect(host.textContent).toContain("Run isolated Python");
      expect(host.textContent).toContain("Read public web pages and PDF text");
      expect(host.querySelectorAll(".tools-settings-card")).toHaveLength(1);
      expect(host.textContent).toContain("One switch");
      expect(host.textContent).not.toContain("Globe button");
      expect(host.textContent).toContain("Search the web with a Brave Search API key");
      expect(host.textContent).toContain("••••1234");
      expect(host.querySelector<HTMLInputElement>('input[type="password"]')?.value).toBe("");
      await act(async()=>[...host.querySelectorAll<HTMLButtonElement>("button")].find(button=>button.textContent==="Remove key")!.click());
      expect(host.textContent).toContain("Removal pending");
      await act(async()=>[...host.querySelectorAll<HTMLButtonElement>("button")].find(button=>button.textContent==="Undo removal")!.click());
      await act(async()=>[...host.querySelectorAll<HTMLButtonElement>("button")].find(button=>button.textContent==="Save settings")!.click());
      expect(save).toHaveBeenCalledWith(expect.objectContaining({remove_brave_search_key:false,brave_search_key:""}));
      await act(async()=>[...host.querySelectorAll<HTMLButtonElement>("button")].find(button=>button.textContent==="Remove key")!.click());
      await act(async()=>[...host.querySelectorAll<HTMLButtonElement>("button")].find(button=>button.textContent==="Save settings")!.click());
      expect(save).toHaveBeenLastCalledWith(expect.objectContaining({remove_brave_search_key:true,brave_search_key:""}));
    }finally{await act(async()=>root.unmount())}
  });

  it("keeps a replacement key hidden until settings are saved",async()=>{
    const {host,root,save,settings}=mount(true);
    try{
      await act(async()=>root.render(<SettingsDialog value={settings} availableModels={{}} preview={vi.fn()} save={save} close={vi.fn()} manageWorkspaces={vi.fn()} onSkillsChanged={vi.fn()}/>));
      await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button=>button.textContent==="Tools")!.click());
      const input=host.querySelector<HTMLInputElement>('input[type="password"]')!;
      await act(async()=>{const setter=Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!;setter.call(input,"new-secret-key");input.dispatchEvent(new Event("input",{bubbles:true}))});
      expect(input.value).toBe("new-secret-key");
      expect(host.textContent).toContain("New key pending");
      expect(host.textContent).not.toContain("new-secret-key");
      await act(async()=>[...host.querySelectorAll<HTMLButtonElement>("button")].find(button=>button.textContent==="Save settings")!.click());
      expect(save).toHaveBeenCalledWith(expect.objectContaining({brave_search_key:"new-secret-key",remove_brave_search_key:false}));
    }finally{await act(async()=>root.unmount())}
  });
});
