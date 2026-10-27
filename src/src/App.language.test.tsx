// @vitest-environment jsdom
import { host, first, mount, recreateRoot } from "./test/appHarness";
import { act } from "react";
import { expect, it, vi } from "vitest";
import { api } from "./api";
import { settingsFixture } from "./test/fixtures";
import russian from "./locales/ru.json";

async function chooseRussian(){
  await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Settings"]')!.click());
  await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button=>button.textContent==="Language")!.click());
  await act(async()=>{
    const select=host.querySelector<HTMLSelectElement>('[aria-label="Interface language"]')!;
    select.value="ru";select.dispatchEvent(new Event("change",{bubbles:true}));
  });
}

it("previews language across the interface and native menu, then restores it on Cancel",async()=>{
  const source={...first,messages:[{...first.messages[0],content:"Settings"}]};
  vi.mocked(api.load).mockResolvedValue(source);
  await mount();await chooseRussian();
  expect(document.documentElement.lang).toBe("ru");
  expect(host.querySelector('[aria-label="'+russian.Settings+'"]')).not.toBeNull();
  expect(host.querySelector(".markdown")?.textContent).toBe("Settings");
  expect(api.updateMenu).toHaveBeenLastCalledWith(expect.objectContaining({language:"ru",items:expect.objectContaining({"chatmark.toggle-sidebar":{enabled:true,text:russian["Hide Sidebar"]}})}));
  await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".modal-footer button")].find(button=>button.textContent===russian.Cancel)!.click());
  expect(document.documentElement.lang).toBe("en");
  expect(host.querySelector('[aria-label="Settings"]')).not.toBeNull();
  expect(api.saveSettings).not.toHaveBeenCalled();
});

it("saves the choice in app settings and restores it on the next mount",async()=>{
  vi.mocked(api.saveSettings).mockImplementation(async input=>({...settingsFixture,language:input.language}));
  await mount();await chooseRussian();
  await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".modal-footer button")].find(button=>button.textContent===russian["Save settings"])!.click());
  expect(api.saveSettings).toHaveBeenCalledWith(expect.objectContaining({language:"ru"}));
  vi.mocked(api.settings).mockResolvedValue({...settingsFixture,language:"ru"});
  await recreateRoot();await mount();
  expect(host.querySelector('[aria-label="'+russian.Settings+'"]')).not.toBeNull();
  expect(document.documentElement.lang).toBe("ru");
});
