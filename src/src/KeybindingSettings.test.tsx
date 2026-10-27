// @vitest-environment jsdom
import { act, useState } from "react";
import { createRoot } from "react-dom/client";
import { expect, it, vi } from "vitest";
import { KeybindingSettings } from "./KeybindingSettings";
import type { Keybindings } from "./keybindings";
import { SettingsDialog } from "./SettingsDialog";
import { settingsFixture } from "./test/fixtures";

it("focuses the recorder after a click and receives keys sent to the active element",async()=>{
  Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});
  const host=document.createElement("div");document.body.append(host);
  const root=createRoot(host);const changed=vi.fn();
  try{
    await act(async()=>root.render(<KeybindingSettings onChange={changed}/>));
    const record=host.querySelector<HTMLButtonElement>('[aria-label="Change shortcut for New conversation"]')!;
    await act(async()=>record.click());
    expect(record.textContent).toBe("Press shortcut…");
    expect(document.activeElement).toBe(record);
    await act(async()=>document.activeElement!.dispatchEvent(new KeyboardEvent("keydown",{key:"j",code:"KeyJ",metaKey:true,bubbles:true,cancelable:true})));
    expect(changed).toHaveBeenCalledWith({"chatmark.new-conversation":"CmdOrCtrl+J"});
  }finally{await act(async()=>root.unmount());host.remove()}
});

it("records assignments, reports conflicts and supports disabling and restoring defaults",async()=>{
  Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});
  const host=document.createElement("div");const root=createRoot(host);const changed=vi.fn();
  function Harness(){const [value,setValue]=useState<Keybindings>({});return <KeybindingSettings value={value} onChange={next=>{setValue(next);changed(next)}}/>}
  const button=(label:string)=>host.querySelector<HTMLButtonElement>(`[aria-label="${label}"]`)!;
  const record=async(key:string)=>{
    await act(async()=>button("Change shortcut for New conversation").click());
    await act(async()=>button("Change shortcut for New conversation").dispatchEvent(new KeyboardEvent("keydown",{key,code:`Key${key}`,metaKey:true,bubbles:true,cancelable:true})));
  };
  try{
    await act(async()=>root.render(<Harness/>));
    await record("K");
    expect(host.querySelector('[role="alert"]')?.textContent).toContain("Search conversations");
    expect(changed).not.toHaveBeenCalled();
    await record("J");
    expect(changed).toHaveBeenLastCalledWith({"chatmark.new-conversation":"CmdOrCtrl+J"});
    await act(async()=>button("Disable shortcut for New conversation").click());
    expect(changed).toHaveBeenLastCalledWith({"chatmark.new-conversation":""});
    await act(async()=>button("Reset shortcut for New conversation").click());
    expect(changed).toHaveBeenLastCalledWith({});
    await act(async()=>button("Change shortcut for Send message").click());
    await act(async()=>button("Change shortcut for Send message").dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",shiftKey:true,bubbles:true,cancelable:true})));
    expect(changed).toHaveBeenLastCalledWith({"chatmark.composer.submit":"Shift+Enter"});
    await act(async()=>button("Change shortcut for Insert new line").click());
    await act(async()=>button("Change shortcut for Insert new line").dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true})));
    expect(changed).toHaveBeenLastCalledWith({"chatmark.composer.submit":"Shift+Enter","chatmark.composer.newline":"Enter"});
  }finally{await act(async()=>root.unmount())}
});

it("keeps keybinding edits in the settings draft until Save settings is clicked",async()=>{
  const host=document.createElement("div");const root=createRoot(host);const save=vi.fn();const close=vi.fn();
  try{
    await act(async()=>root.render(<SettingsDialog value={settingsFixture} availableModels={{}} preview={vi.fn()} save={save} close={close} manageWorkspaces={vi.fn()} onSkillsChanged={vi.fn()}/>));
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button=>button.textContent==="Keybindings")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Change shortcut for New conversation"]')!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Change shortcut for New conversation"]')!.dispatchEvent(new KeyboardEvent("keydown",{key:"j",code:"KeyJ",ctrlKey:true,bubbles:true,cancelable:true})));
    expect(save).not.toHaveBeenCalled();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".modal-footer button")].find(button=>button.textContent==="Save settings")!.click());
    expect(save).toHaveBeenCalledWith(expect.objectContaining({keybindings:{"chatmark.new-conversation":"CmdOrCtrl+J"}}));
  }finally{await act(async()=>root.unmount())}
});
