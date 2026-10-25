// @vitest-environment jsdom
import { host, first, second, mount, clickConversation, unlockCurrentConversation } from "./test/appHarness";
import { act } from "react";
import { describe, expect, it, vi } from "vitest";
import { api } from "./api";

describe("application encryption", () => {
  it("opens an in-app password dialog and encrypts after matching confirmation", async () => {
    const secured={...first,encrypted:true};
    vi.mocked(api.encrypt).mockResolvedValue(secured);
    vi.mocked(api.list).mockImplementation(async()=>[vi.mocked(api.encrypt).mock.calls.length?secured:first,second]);
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="second"?second:vi.mocked(api.encrypt).mock.calls.length?secured:first));
    await mount();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].find(button=>button.textContent==="Delete")!.click());
    expect(host.querySelector(".undo-toast")?.textContent).toContain("Undo");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Conversation actions"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".conversation-toolbox-menu button")].find(button=>button.textContent==="Encrypt conversation…")!.click());
    const dialog=host.querySelector<HTMLElement>('[role="dialog"][aria-label="Encrypt conversation"]')!;
    expect(dialog).toBeTruthy();
    expect(api.encrypt).not.toHaveBeenCalled();
    const [password,confirmation]=dialog.querySelectorAll<HTMLInputElement>('input[type="password"]');
    const enter=async(input:HTMLInputElement,value:string)=>act(async()=>{
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!.call(input,value);
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await enter(password,"secret");
    await enter(confirmation,"different");
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(dialog.querySelector('[role="alert"]')?.textContent).toBe("Passwords do not match.");
    expect(api.encrypt).not.toHaveBeenCalled();
    await enter(confirmation,"secret");
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(api.encrypt).toHaveBeenCalledWith("first","secret");
    expect(host.querySelector('[role="dialog"][aria-label="Encrypt conversation"]')).toBeNull();
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Conversation actions"]')!.click());
    expect([...host.querySelectorAll<HTMLButtonElement>(".conversation-toolbox-menu button")].some(button=>button.textContent==="Lock now")).toBe(true);
    expect(host.querySelector(".undo-toast")).toBeNull();
  });

  it("unlocks an encrypted conversation through the in-app password dialog", async () => {
    const secured={...second,encrypted:true};
    vi.mocked(api.list).mockResolvedValue([first,secured]);
    vi.mocked(api.load).mockImplementation(async id=>{
      if(id==="second")throw new Error("Unlock this conversation first.");
      return structuredClone(first);
    });
    vi.mocked(api.unlock).mockRejectedValueOnce(new Error("Incorrect password")).mockResolvedValue(secured);
    await mount();
    await clickConversation("Second conversation");
    expect(host.querySelector('[role="dialog"][aria-label="Unlock conversation"]')).toBeNull();
    expect(host.querySelector(".locked-conversation h1")?.textContent).toBe("Conversation is locked");
    expect(host.querySelector(".locked-conversation p")?.textContent).toBe("Enter the password to view its messages.");
    expect([...host.querySelectorAll(".conversation-row")].find(row=>row.textContent?.includes("Second conversation"))?.querySelector('[aria-label="Locked conversation"]')).toBeTruthy();
    await act(async()=>host.querySelector<HTMLButtonElement>(".locked-conversation button")!.click());
    const dialog=host.querySelector<HTMLElement>('[role="dialog"][aria-label="Unlock conversation"]')!;
    expect(dialog).toBeTruthy();
    const input=dialog.querySelector<HTMLInputElement>('input[type="password"]')!;
    await act(async()=>{
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!.call(input,"secret");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(dialog.querySelector('[role="alert"]')?.textContent).toBe("Incorrect password");
    expect(host.querySelector('[role="dialog"][aria-label="Unlock conversation"]')).toBeTruthy();
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(api.unlock).toHaveBeenCalledWith("second","secret");
    expect(host.querySelector('[role="dialog"][aria-label="Unlock conversation"]')).toBeNull();
    expect(host.querySelector(".markdown")?.textContent).toContain("Body of Second conversation");
    expect([...host.querySelectorAll(".conversation-row")].find(row=>row.textContent?.includes("Second conversation"))?.querySelector('[aria-label="Unlocked conversation"]')).toBeTruthy();
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Conversation actions"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".conversation-toolbox-menu button")].find(button=>button.textContent==="Lock now")!.click());
    expect(host.querySelector(".locked-conversation h1")?.textContent).toBe("Conversation is locked");
    expect([...host.querySelectorAll(".conversation-row")].find(row=>row.textContent?.includes("Second conversation"))?.querySelector('[aria-label="Locked conversation"]')).toBeTruthy();
  });

  it("shows the locked screen without a password prompt on startup", async () => {
    const secured={...second,encrypted:true};
    localStorage.setItem("chatmark-active-conversation","second");
    vi.mocked(api.list).mockResolvedValue([first,secured]);
    await mount();
    expect(host.querySelector(".locked-conversation h1")?.textContent).toBe("Conversation is locked");
    expect(host.querySelector('[role="dialog"][aria-label="Unlock conversation"]')).toBeNull();
    expect(api.load).not.toHaveBeenCalledWith("second");
    expect([...host.querySelectorAll(".conversation-row")].find(row=>row.textContent?.includes("Second conversation"))?.querySelector('[aria-label="Locked conversation"]')).toBeTruthy();
  });

  it("creates an encrypted branch through an in-app dialog", async () => {
    const secured={...first,encrypted:true};
    const branch={...secured,id:"branch",title:first.messages[0].content,parent_conversation_id:first.id,forked_from_message_id:first.messages[0].id};
    vi.mocked(api.list).mockImplementation(async()=>vi.mocked(api.fork).mock.calls.length?[secured,branch]:[secured]);
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="branch"?branch:secured));
    vi.mocked(api.fork).mockResolvedValue(branch);
    vi.mocked(api.unlock).mockResolvedValue(secured);
    await mount();
    await unlockCurrentConversation();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].find(button=>button.textContent==="Branch")!.click());
    const dialog=host.querySelector<HTMLElement>('[role="dialog"][aria-label="Create branch"]')!;
    expect(dialog).toBeTruthy();
    expect(api.fork).not.toHaveBeenCalled();
    const [password,confirmation]=dialog.querySelectorAll<HTMLInputElement>('input[type="password"]');
    const enter=async(input:HTMLInputElement,value:string)=>act(async()=>{
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value")!.set!.call(input,value);
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await enter(password,"secret");
    await enter(confirmation,"different");
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(dialog.querySelector('[role="alert"]')?.textContent).toBe("Passwords do not match.");
    expect(api.fork).not.toHaveBeenCalled();
    await enter(confirmation,"secret");
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(api.fork).toHaveBeenCalledWith("first",first.messages[0].id,"secret",true);
    expect(api.lock).toHaveBeenCalledWith("first");
    expect(host.querySelector('[role="dialog"][aria-label="Create branch"]')).toBeNull();
    expect(host.querySelector<HTMLInputElement>(".title-input")?.value).toBe(first.messages[0].content);
  });

  it("requires an explicit choice before creating an unencrypted branch", async () => {
    const secured={...first,encrypted:true};
    const branch={...first,id:"plain-branch",title:first.messages[0].content,parent_conversation_id:first.id,forked_from_message_id:first.messages[0].id};
    vi.mocked(api.list).mockImplementation(async()=>vi.mocked(api.fork).mock.calls.length?[secured,branch]:[secured]);
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="plain-branch"?branch:secured));
    vi.mocked(api.fork).mockResolvedValue(branch);
    vi.mocked(api.unlock).mockResolvedValue(secured);
    await mount();
    await unlockCurrentConversation();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].find(button=>button.textContent==="Branch")!.click());
    const dialog=host.querySelector<HTMLElement>('[role="dialog"][aria-label="Create branch"]')!;
    await act(async()=>dialog.querySelector<HTMLInputElement>('.branch-encryption-choice input')!.click());
    expect(dialog.querySelector(".branch-dialog-warning")?.textContent).toContain("readable on disk");
    expect(dialog.querySelectorAll('input[type="password"]')).toHaveLength(0);
    await act(async()=>dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    expect(api.fork).toHaveBeenCalledWith("first",first.messages[0].id,null,false);
  });
});
