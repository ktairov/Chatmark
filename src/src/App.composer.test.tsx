// @vitest-environment jsdom
import { host, root, recreateRoot, first, second, mount, clickConversation } from "./test/appHarness";
import { act } from "react";
import { describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { conversationFixture, settingsFixture, deferred } from "./test/fixtures";
import type { Attachment, Conversation } from "./model";

describe("application composer", () => {
  it("uses saved keybindings in the composer and native menu instead of the old submit shortcut",async()=>{
    const keybindings={"chatmark.composer.submit":"CmdOrCtrl+J","chatmark.search":"CmdOrCtrl+L"};
    vi.mocked(api.settings).mockResolvedValue({...settingsFixture,keybindings});
    vi.mocked(api.append).mockResolvedValue(structuredClone(first));
    await mount();
    expect(api.updateMenu).toHaveBeenLastCalledWith(expect.objectContaining({keybindings}));
    expect(host.querySelector(".search kbd")?.textContent).toMatch(/(?:⌘|Ctrl) L/);
    await act(async()=>{
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"Send with a custom shortcut");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
    await act(async()=>input.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",metaKey:true,bubbles:true,cancelable:true})));
    expect(api.append).not.toHaveBeenCalled();
    await act(async()=>input.dispatchEvent(new KeyboardEvent("keydown",{key:"j",code:"KeyJ",metaKey:true,bubbles:true,cancelable:true})));
    expect(api.append).toHaveBeenCalledWith(first.id,expect.objectContaining({content:"Send with a custom shortcut"}));
  });

  it.each(["chat", "workspace", "return-to-chat"])("discards a copied attachment after a %s selection change", async change => {
    const pending=deferred<Attachment>();
    vi.mocked(api.chooseAttachment).mockResolvedValue("/tmp/reference.txt");
    vi.mocked(api.attach).mockReturnValue(pending.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('[title="Attach a copy"]')!.click());
    expect(api.attach).toHaveBeenCalledWith(first.id,"/tmp/reference.txt",true);
    if(change==="workspace"){
      vi.mocked(api.switchWorkspace).mockResolvedValue({...settingsFixture,workspace_root:"/workspace/two"});
      await act(async()=>{
        const picker=host.querySelector<HTMLSelectElement>('[aria-label="Workspace"]')!;
        picker.value="/workspace/two";picker.dispatchEvent(new Event("change",{bubbles:true}));
      });
    }else{
      await clickConversation("Second conversation");
      if(change==="return-to-chat")await clickConversation("First conversation");
    }
    await act(async()=>pending.resolve({id:"old-attachment",name:"Old attachment",kind:"file",path:".chatmark/assets/first/reference.txt",copied:true}));
    expect(host.querySelector(".pending-attachments")).toBeNull();
  });

  it("does not start copying after the file picker belongs to an old selection", async()=>{
    const pending=deferred<string|null>();
    vi.mocked(api.chooseAttachment).mockReturnValue(pending.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('[title="Attach a copy"]')!.click());
    await clickConversation("Second conversation");
    await act(async()=>pending.resolve("/tmp/reference.txt"));
    expect(api.attach).not.toHaveBeenCalled();
    expect(host.querySelector(".pending-attachments")).toBeNull();
  });

  it("keeps attachments when materializing the current draft changes its ID", async()=>{
    vi.mocked(api.chooseAttachment).mockResolvedValue("/tmp/reference.txt");
    vi.mocked(api.attach).mockResolvedValue({id:"attachment",name:"Draft attachment",kind:"file",path:".chatmark/assets/created/reference.txt",copied:true});
    const created=conversationFixture("created");
    vi.mocked(api.load).mockImplementation(async id=>id==="created"?structuredClone(created):structuredClone(first));
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('[title="New conversation"]')!.click());
    vi.mocked(api.list).mockResolvedValue([created,first,second]);
    await act(async()=>host.querySelector<HTMLButtonElement>('[title="Attach a copy"]')!.click());
    expect(api.attach).toHaveBeenCalledWith("created","/tmp/reference.txt",true);
    expect(host.querySelector(".pending-attachments")?.textContent).toContain("Draft attachment");
  });

  it("references another conversation and one of its messages with @", async () => {
    vi.mocked(api.append).mockImplementation(async (_id, input) => ({...first,messages:[...first.messages,{...first.messages[0],id:"new-user",content:input.content,attachments:input.attachments}]}));
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Add reference"]')!.click());
    expect(host.querySelector<HTMLTextAreaElement>(".composer textarea")?.value).toBe("@");
    expect(host.querySelector('.reference-picker-menu [role="option"]')?.textContent).toBe("Second conversation");
    await act(async()=>host.querySelector<HTMLTextAreaElement>(".composer textarea")!.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true})));
    expect(host.querySelector(".pending-attachments")?.textContent).toContain("Second conversation");
    expect(host.querySelector<HTMLTextAreaElement>(".composer textarea")?.value).toBe("");
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Add reference"]')!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Show messages in Second conversation"]')!.click());
    expect(host.querySelectorAll('.reference-picker-message')).toHaveLength(1);
    await act(async()=>host.querySelector<HTMLButtonElement>('.reference-picker-message')!.click());
    expect(host.querySelector(".pending-attachments")?.textContent).toContain("user:");
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.textContent?.includes("Add to chat"))!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.append).toHaveBeenCalledWith("first",expect.objectContaining({attachments:[
      expect.objectContaining({kind:"conversation",path:"second"}),
      expect.objectContaining({kind:"message",path:"second/second-message"}),
    ]}));
    await act(async()=>host.querySelector<HTMLButtonElement>('.attachments .reference-link')!.click());
    expect(api.load).toHaveBeenCalledWith("second");
    expect(host.querySelector(".messages")?.textContent).toContain("Body of Second conversation");
  });

  it("pastes an image and sends it without requiring message text", async () => {
    vi.useRealTimers();
    vi.mocked(api.attachImage).mockResolvedValue({id:"image-1",name:"pasted.png",kind:"image",path:".chatmark/assets/first/pasted.png",copied:true});
    vi.mocked(api.append).mockResolvedValue(structuredClone(first));
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button => button.textContent?.includes("Add to chat"))!.click());
    const file=new File([new Uint8Array([137,80,78,71,13,10,26,10])],"screenshot.png",{type:"image/png"});
    const paste=new Event("paste",{bubbles:true,cancelable:true});
    Object.defineProperty(paste,"clipboardData",{value:{items:[{kind:"file",type:"image/png",getAsFile:()=>file}],getData:()=>""}});
    await act(async()=>{host.querySelector<HTMLTextAreaElement>(".composer textarea")!.dispatchEvent(paste);await new Promise(resolve=>setTimeout(resolve,50))});
    expect(paste.defaultPrevented).toBe(true);
    expect(host.querySelector(".pending-image-preview")).not.toBeNull();
    const send=host.querySelector<HTMLButtonElement>(".send-primary")!;
    expect(send.disabled).toBe(false);
    await act(async()=>send.click());
    expect(api.attachImage).toHaveBeenCalledWith("first",expect.any(String),"image/png");
    expect(api.append).toHaveBeenCalledWith("first",expect.objectContaining({content:"",attachments:[expect.objectContaining({kind:"image"})]}));
  });

  it("shows a saved image in the message", async () => {
    const image={id:"image-1",name:"pasted.png",kind:"image",path:".chatmark/assets/first/pasted.png",copied:true};
    const withImage={...first,messages:[{...first.messages[0],attachments:[image]}]};
    vi.mocked(api.load).mockResolvedValue(withImage);
    vi.mocked(api.readImageAttachment).mockResolvedValue("data:image/png;base64,iVBORw0KGgo=");
    await mount();
    expect(api.readImageAttachment).toHaveBeenCalledWith("first","image-1");
    expect(host.querySelector<HTMLImageElement>(".message-image")?.src).toContain("data:image/png;base64,");
  });

  it("uses the selected send mode for Enter without running it on selection", async () => {
    vi.mocked(api.append).mockResolvedValue(structuredClone(first));
    await mount();
    expect(host.querySelector<HTMLButtonElement>(".send-primary")?.textContent).toBe("Send");
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button => button.textContent?.includes("Add to chat"))!.click());
    expect(api.append).not.toHaveBeenCalled();
    expect(host.querySelector<HTMLButtonElement>(".send-primary")?.disabled).toBe(true);
    expect(host.querySelector(".send-actions")?.classList.contains("send-actions-disabled")).toBe(true);
    await act(async () => {
      const input = host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(input, "Only save this");
      input.dispatchEvent(new Event("input", {bubbles: true}));
    });
    expect(host.querySelector(".send-actions")?.classList.contains("send-actions-disabled")).toBe(false);
    await act(async () => host.querySelector<HTMLTextAreaElement>(".composer textarea")!.dispatchEvent(new KeyboardEvent("keydown", {key: "Enter", bubbles: true,cancelable:true})));
    expect(api.append).toHaveBeenCalledWith("first", expect.objectContaining({content: "Only save this"}));
    expect(api.generate).not.toHaveBeenCalled();
  });

  it("inserts a new line at the selection with Command-Enter without sending",async()=>{
    await mount();
    const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
    await act(async()=>{
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"before selected after");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async()=>{
      input.setSelectionRange(7,15);
      input.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",metaKey:true,bubbles:true,cancelable:true}));
    });
    expect(input.value).toBe("before \n after");
    expect(input.selectionStart).toBe(8);
    expect(api.append).not.toHaveBeenCalled();
    await act(async()=>{
      input.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",isComposing:true,bubbles:true,cancelable:true}));
      input.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",keyCode:229,bubbles:true,cancelable:true}));
    });
    expect(input.value).toBe("before \n after");
    expect(api.append).not.toHaveBeenCalled();
  });

  it("can configure Enter for new lines and Shift-Enter for sending independently",async()=>{
    vi.mocked(api.settings).mockResolvedValue({...settingsFixture,keybindings:{"chatmark.composer.submit":"Shift+Enter","chatmark.composer.newline":"Enter"}});
    vi.mocked(api.append).mockResolvedValue(structuredClone(first));
    await mount();
    const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
    await act(async()=>{
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"Message");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async()=>input.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true})));
    expect(input.value).toBe("Message\n");
    expect(api.append).not.toHaveBeenCalled();
    await act(async()=>input.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",shiftKey:true,bubbles:true,cancelable:true})));
    expect(api.append).toHaveBeenCalledWith(first.id,expect.objectContaining({content:"Message"}));
  });

  it("saves a message without generation, then generates its pending response", async () => {
    let saved = structuredClone(first);
    vi.mocked(api.load).mockImplementation(async id => structuredClone(id === "first" ? saved : second));
    vi.mocked(api.append).mockImplementation(async (_id, message) => {
      saved = {...saved, messages: [...saved.messages, {...saved.messages[0], id: "new-user", content: message.content}]};
      return structuredClone(saved);
    });
    vi.mocked(api.generate).mockImplementation(async () => structuredClone(saved));
    await mount();
    await act(async () => {
      const input = host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(input, "Saved for later");
      input.dispatchEvent(new Event("input", {bubbles: true}));
    });
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button => button.textContent?.includes("Add to chat"))!.click());
    const sendButton = host.querySelector<HTMLButtonElement>(".send-primary")!;
    expect(sendButton.textContent).toBe("Add to chat");
    expect(sendButton.querySelector("svg")?.getAttribute("class")).toContain("lucide-send");
    expect(api.append).not.toHaveBeenCalled();
    await act(async () => sendButton.click());
    expect(api.append).toHaveBeenCalledOnce();
    expect(api.generate).not.toHaveBeenCalled();
    expect(host.querySelector(".messages")?.textContent).toContain("Saved for later");
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button => button.querySelector("strong")?.textContent === "Continue reply")!.click());
    expect(sendButton.textContent).toBe("Continue reply");
    expect(sendButton.querySelector("svg")?.getAttribute("class")).toContain("lucide-sparkles");
    expect(api.generate).not.toHaveBeenCalled();
    await act(async () => sendButton.click());
    expect(api.generate).toHaveBeenCalledWith("first");
    expect(api.append).toHaveBeenCalledOnce();
  });

  it("selects a slash skill without sending and attaches it only to the next user message", async () => {
    vi.mocked(api.skills).mockResolvedValue([{id:"explain-code",name:"Explain Code",description:"Explain unfamiliar code",content:"---\nname: Explain Code\ndescription: Explain unfamiliar code\n---\nExplain clearly."}]);
    vi.mocked(api.append).mockImplementation(async (_id, message) => ({...first,messages:[...first.messages,{...first.messages[0],id:"new-user",content:message.content,skill_ids:message.skill_ids}]}));
    await mount();
    const toolbarButtons = [...host.querySelectorAll<HTMLButtonElement>(".composer-toolbar .attach-button")];
    expect(toolbarButtons.map(button => button.getAttribute("aria-label") || button.getAttribute("title"))).toEqual(["Attach a copy", "Add reference", "Skills", "Tools"]);
    expect(toolbarButtons[2].textContent?.trim()).toBe("");
    const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
    await act(async()=>{
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"/");
      input.dispatchEvent(new Event("input",{bubbles:true}));
      input.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true}));
    });
    expect(api.append).not.toHaveBeenCalled();
    expect(api.generate).not.toHaveBeenCalled();
    expect(input.value).toBe("");
    expect(host.querySelector(".skill-chip")?.textContent).toContain("Explain Code");
    await act(async()=>{
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"Explain this");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.textContent?.includes("Add to chat"))!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.append).toHaveBeenCalledWith("first",expect.objectContaining({content:"Explain this",skill_ids:["explain-code"]}));
    expect(host.querySelector(".skill-chip")).toBeNull();
  });

  it("toggles all tools together and preserves the choice across chats and restarts", async () => {
    await mount();
    const enabled=()=>host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed");
    expect(enabled()).toBe("false");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Tools"]')!.click());
    expect(enabled()).toBe("true");
    expect(host.querySelector(".composer-hint")?.textContent).toContain("Tools enabled");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.textContent?.includes("Continue reply"))!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.generate).toHaveBeenCalledWith("first",true,true);
    await clickConversation("Second conversation");
    expect(enabled()).toBe("false");
    await clickConversation("First conversation");
    expect(enabled()).toBe("true");
    await act(async()=>root.unmount());recreateRoot();await mount();
    expect(enabled()).toBe("true");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Tools"]')!.click());
    expect(enabled()).toBe("false");
    await act(async()=>root.unmount());recreateRoot();await mount();
    expect(enabled()).toBe("false");
  });

  it("restores an existing web-only preference as unified tools",async()=>{
    localStorage.setItem(`chatmark-web-tools-enabled:${encodeURIComponent(settingsFixture.workspace_root)}:first`,"true");
    await mount();
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("true");
  });

  it("keeps Tools enabled when an unsaved chat gets its permanent ID", async () => {
    vi.mocked(api.append).mockImplementation(async(id,message)=>({
      ...conversationFixture(id),
      messages:[{...first.messages[0],id:"new-user",content:message.content}],
    }));
    vi.mocked(api.generate).mockImplementation(async id=>conversationFixture(id));
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="New conversation"]')!.click());
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("true");
    await act(async()=>{
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"List files");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.generate).toHaveBeenCalledWith("created",true,true);
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(localStorage.getItem(`chatmark-tools-enabled:${encodeURIComponent(settingsFixture.workspace_root)}:created`)).toBe("true");
  });

  it.each(["Add to chat", "Continue reply"])("starts new conversations with Tools enabled and Send after choosing %s", async action => {
    await mount();
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("false");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent===action)!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="New conversation"]')!.click());
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(host.querySelector(".send-primary")?.textContent).toBe("Send");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Tools"]')!.click());
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("false");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="New conversation"]')!.click());
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(host.querySelector(".send-primary")?.textContent).toBe("Send");
  });

  it("keeps Tools disabled when explicitly disabled before saving a new conversation", async () => {
    vi.mocked(api.append).mockImplementation(async(id,message)=>({
      ...conversationFixture(id),messages:[{...first.messages[0],id:"new-user",content:message.content}],
    }));
    vi.mocked(api.generate).mockImplementation(async id=>conversationFixture(id));
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="New conversation"]')!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Tools"]')!.click());
    await act(async()=>{
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"Reply without tools");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.generate).toHaveBeenCalledWith("created");
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("false");
    await clickConversation("Second conversation");
    expect(host.querySelector('[aria-label="Tools"]')?.getAttribute("aria-pressed")).toBe("false");
  });




  it("continues the latest completed answer without sending the draft", async () => {
    const answered = structuredClone(first);
    answered.messages.push({...answered.messages[0], id: "answer", role: "assistant", content: "Initial answer"});
    vi.mocked(api.load).mockResolvedValue(answered);
    vi.mocked(api.continueReply).mockResolvedValue(answered);
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button => button.querySelector("strong")?.textContent === "Continue reply")!.click());
    expect(api.continueReply).not.toHaveBeenCalled();
    const sendButton = host.querySelector<HTMLButtonElement>(".send-primary")!;
    expect(sendButton.textContent).toBe("Continue reply");
    await act(async () => sendButton.click());
    expect(api.continueReply).toHaveBeenCalledWith("first", "answer");
    expect(api.append).not.toHaveBeenCalled();
  });

  it("creates a virtual conversation only when the first message is sent", async () => {
    let saved: Conversation = {...conversationFixture("created", "New conversation"), messages: []};
    vi.mocked(api.create).mockImplementation(async input => {
      saved = {...saved, title:input.title||"New conversation", default_provider:input.default_provider, default_model:input.default_model};
      return structuredClone(saved);
    });
    vi.mocked(api.save).mockImplementation(async value => {saved=structuredClone(value);return structuredClone(saved)});
    vi.mocked(api.append).mockImplementation(async (_id,message) => {
      saved={...saved,messages:[{...first.messages[0],id:"first-message",content:message.content}]};
      return structuredClone(saved);
    });
    vi.mocked(api.generate).mockImplementation(async () => structuredClone(saved));
    vi.mocked(api.list).mockImplementation(async () => [first,second,...(saved.messages.length?[saved]:[])]);
    vi.mocked(api.load).mockImplementation(async id => structuredClone(id==="created"?saved:id==="second"?second:first));
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="New conversation"]')!.click());
    expect(api.create).not.toHaveBeenCalled();
    await act(async () => {
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"First question");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    await act(async () => host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.create).toHaveBeenCalledOnce();
    expect(api.append).toHaveBeenCalledWith("created",expect.objectContaining({content:"First question"}));
    expect(host.querySelector<HTMLInputElement>(".title-input")?.value).toBe("First question");
  });
});
