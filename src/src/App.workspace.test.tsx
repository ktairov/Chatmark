// @vitest-environment jsdom
import { host, first, mount, generationHarness, menuHarness, unlockCurrentConversation } from "./test/appHarness";
import { act } from "react";
import { expect, it, vi } from "vitest";
import { api } from "./api";
import { deferred, settingsFixture } from "./test/fixtures";
import type { Conversation } from "./model";

const recovery=()=>host.querySelector<HTMLElement>('[aria-label="Workspace unavailable"]')!;
const click=async(name:string,scope:ParentNode=host)=>act(async()=>[...scope.querySelectorAll<HTMLButtonElement>("button")].find(button=>button.textContent===name)!.click());
const draft=async(text:string)=>act(async()=>{
  const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
  Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,text);
  input.dispatchEvent(new Event("input",{bubbles:true}));
});

it("opens recovery instead of scanning a missing workspace and keeps global settings usable",async()=>{
  vi.mocked(api.workspaceStatus).mockResolvedValue(false);
  vi.mocked(api.saveSettings).mockResolvedValue(settingsFixture);
  await mount();
  expect(recovery().textContent).toContain(settingsFixture.workspace_root);
  expect(api.list).not.toHaveBeenCalled();
  expect(api.folders).not.toHaveBeenCalled();
  expect(api.tasks).not.toHaveBeenCalled();
  await click("Settings",recovery());
  await click("Save settings");
  expect(api.saveSettings).toHaveBeenCalledOnce();
  expect(recovery()).not.toBeNull();
  expect(api.list).not.toHaveBeenCalled();
  const menu=vi.mocked(api.updateMenu).mock.calls.at(-1)![0];
  expect(menu.items["chatmark.settings"].enabled).toBe(true);
  expect(menu.items["chatmark.new-conversation"].enabled).toBe(false);
});

it("retries the same restored path and reloads conversations without restarting the app",async()=>{
  let available=false;
  vi.mocked(api.workspaceStatus).mockImplementation(async()=>available);
  vi.mocked(api.switchWorkspace).mockResolvedValue(settingsFixture);
  await mount();
  available=true;
  await click("Retry",recovery());
  expect(api.switchWorkspace).toHaveBeenCalledWith(settingsFixture.workspace_root);
  expect(recovery()).toBeNull();
  expect(host.querySelector(".composer textarea")).not.toBeNull();
  expect(api.load).toHaveBeenCalledWith(first.id);
});

it("stops generation on workspace loss, preserves received text and restores the draft on retry",async()=>{
  let available=true;
  vi.mocked(api.workspaceStatus).mockImplementation(async()=>available);
  vi.mocked(api.switchWorkspace).mockResolvedValue(settingsFixture);
  const pending=deferred<Conversation>();
  vi.mocked(api.generate).mockReturnValue(pending.promise);
  await mount();
  await draft("Unsent draft");
  await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
  await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".send-actions-menu button")].find(button=>button.textContent?.includes("Continue reply"))!.click());
  await click("Continue reply");
  await act(async()=>generationHarness.handler?.({conversation_id:first.id,kind:"content",delta:"Received partial answer"}));
  available=false;
  await act(async()=>window.dispatchEvent(new Event("focus")));
  expect(api.stop).toHaveBeenCalledWith(first.id);
  expect([...recovery().querySelectorAll<HTMLTextAreaElement>("textarea")].map(input=>input.value)).toEqual(["Unsent draft","Received partial answer"]);
  await act(async()=>pending.reject(new Error("Workspace folder is unavailable")));
  expect(host.querySelector(".error-toast")).toBeNull();
  available=true;
  await click("Retry",recovery());
  expect(host.querySelector<HTMLTextAreaElement>(".composer textarea")?.value).toBe("Unsent draft");
  expect(host.textContent).toContain("Unsaved text from an unavailable workspace");
});

it("can forget the last missing workspace and select another without recreating the old folder",async()=>{
  vi.mocked(api.workspaceStatus).mockImplementation(async path=>path==="/workspace/two");
  vi.mocked(api.forgetWorkspace).mockResolvedValue({...settingsFixture,workspace_root:"",workspace_roots:["/workspace/two"]});
  vi.mocked(api.chooseWorkspace).mockResolvedValue("/workspace/two");
  vi.mocked(api.switchWorkspace).mockResolvedValue({...settingsFixture,workspace_root:"/workspace/two"});
  await mount();
  await click("Remove from list",recovery());
  expect(api.forgetWorkspace).toHaveBeenCalledWith(settingsFixture.workspace_root);
  expect(host.textContent).toContain("No workspace selected");
  await click("Open Existing…",recovery());
  expect(api.switchWorkspace).toHaveBeenCalledWith("/workspace/two");
  expect(recovery()).toBeNull();
});

it("opens the workspace manager through the native menu while the folder is unavailable",async()=>{
  vi.mocked(api.workspaceStatus).mockResolvedValue(false);
  await mount();
  await act(async()=>menuHarness.handler?.("chatmark.workspace.manage"));
  expect(host.querySelector(".workspace-manager")).not.toBeNull();
  expect([...host.querySelectorAll<HTMLButtonElement>(".workspace-manager-row button")].find(button=>button.textContent==="Remove")?.disabled).toBe(false);
});

it("ignores a late failed health check from the previous workspace",async()=>{
  const previous=deferred<boolean>();
  let checks=0;
  vi.mocked(api.workspaceStatus).mockImplementation(async path=>path===settingsFixture.workspace_root&&++checks===2?previous.promise:true);
  vi.mocked(api.switchWorkspace).mockResolvedValue({...settingsFixture,workspace_root:"/workspace/two"});
  await mount();
  await act(async()=>menuHarness.handler?.("chatmark.workspace.recent:/workspace/two"));
  await act(async()=>previous.resolve(false));
  expect(recovery()).toBeNull();
  expect(host.querySelector(".composer textarea")).not.toBeNull();
});

it("preserves streamed text when saving fails before the next health poll",async()=>{
  let available=true;
  vi.mocked(api.workspaceStatus).mockImplementation(async()=>available);
  const pending=deferred<Conversation>();
  vi.mocked(api.generate).mockReturnValue(pending.promise);
  await mount();
  await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
  await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".send-actions-menu button")].find(button=>button.textContent?.includes("Continue reply"))!.click());
  await click("Continue reply");
  await act(async()=>generationHarness.handler?.({conversation_id:first.id,kind:"content",delta:"Answer that could not be saved"}));
  available=false;
  vi.mocked(api.load).mockRejectedValue(new Error("Workspace unavailable"));
  await act(async()=>pending.reject(new Error("Could not save response")));
  expect(recovery().querySelector<HTMLTextAreaElement>("textarea")?.value).toBe("Answer that could not be saved");
});

it("clears decrypted recovery text when the application locks on hide",async()=>{
  let available=true;
  const secured={...first,encrypted:true};
  vi.mocked(api.list).mockResolvedValue([secured]);
  vi.mocked(api.unlock).mockResolvedValue(secured);
  vi.mocked(api.load).mockResolvedValue(secured);
  vi.mocked(api.lockAll).mockResolvedValue();
  vi.mocked(api.workspaceStatus).mockImplementation(async()=>available);
  const pending=deferred<Conversation>();
  vi.mocked(api.generate).mockReturnValue(pending.promise);
  await mount();
  await unlockCurrentConversation();
  vi.stubGlobal("confirm",()=>true);
  await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
  await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".send-actions-menu button")].find(button=>button.textContent?.includes("Continue reply"))!.click());
  await click("Continue reply");
  await act(async()=>generationHarness.handler?.({conversation_id:first.id,kind:"content",delta:"Decrypted partial answer"}));
  available=false;
  await act(async()=>window.dispatchEvent(new Event("focus")));
  expect(recovery().querySelector<HTMLTextAreaElement>("textarea")?.value).toBe("Decrypted partial answer");
  const descriptor=Object.getOwnPropertyDescriptor(document,"visibilityState");
  Object.defineProperty(document,"visibilityState",{configurable:true,value:"hidden"});
  try{
    await act(async()=>document.dispatchEvent(new Event("visibilitychange")));
    expect(recovery().querySelector("textarea")).toBeNull();
  }finally{
    if(descriptor)Object.defineProperty(document,"visibilityState",descriptor);else Reflect.deleteProperty(document,"visibilityState");
    await act(async()=>pending.reject(new Error("Stopped")));
  }
});
