// @vitest-environment jsdom
import { host, first, second, mount, clickConversation, unlockCurrentConversation, generationHarness } from "./test/appHarness";
import { act } from "react";
import { describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { deferred, settingsFixture, versionedConversationStore } from "./test/fixtures";
import type { Conversation } from "./model";

describe("application compact", () => {
  it("can retry Compact after a provider failure without a false revision conflict",async()=>{
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"answer",role:"assistant",content:"Answer"});
    const stored=versionedConversationStore(source,second);
    vi.mocked(api.load).mockImplementation(stored.load);
    vi.mocked(api.save).mockImplementation(stored.save);
    vi.mocked(api.compact).mockRejectedValueOnce(new Error("Provider unavailable")).mockImplementationOnce(()=>stored.load(source.id));
    await mount();
    const select=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>select[0].click());
    await act(async()=>select[1].click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    expect(api.compact).toHaveBeenCalledOnce();
    const revision=(await stored.load(source.id)).updated_at;
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    expect(vi.mocked(api.save).mock.calls[1][0].updated_at).toBe(revision);
    expect(api.compact).toHaveBeenCalledTimes(2);
    expect(host.textContent).not.toContain("changed on disk");
  });

  it("retains the saved revision when stopped before Compact starts",async()=>{
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"answer",role:"assistant",content:"Answer"});
    const stored=versionedConversationStore(source,second);
    const pending=deferred<Conversation>();
    vi.mocked(api.load).mockImplementation(stored.load);
    vi.mocked(api.save).mockReturnValueOnce(pending.promise).mockImplementation(stored.save);
    vi.mocked(api.compact).mockImplementation(()=>stored.load(source.id));
    await mount();
    const select=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>select[0].click());
    await act(async()=>select[1].click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".composer button")].find(button=>button.textContent==="Stop")!.click());
    await act(async()=>pending.resolve(await stored.save(source)));
    expect(api.compact).not.toHaveBeenCalled();
    const revision=(await stored.load(source.id)).updated_at;
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    expect(vi.mocked(api.save).mock.calls[1][0].updated_at).toBe(revision);
    expect(api.compact).toHaveBeenCalledOnce();
  });

  it("asks before compacting an encrypted chat with its actual remote provider", async () => {
    const secured=structuredClone(first);
    secured.encrypted=true;
    secured.messages.push({...secured.messages[0],id:"second-message",role:"assistant",content:"Response"});
    vi.mocked(api.settings).mockResolvedValue({...settingsFixture,providers:[...settingsFixture.providers,{
      ...settingsFixture.providers[0],id:"remote",name:"Remote service",kind:"openai",local:false,
      models:["remote-model"],default_model:"remote-model",
    }]});
    vi.mocked(api.list).mockResolvedValue([secured]);
    vi.mocked(api.load).mockResolvedValue(secured);
    vi.mocked(api.unlock).mockResolvedValue(secured);
    vi.mocked(api.compact).mockResolvedValue(secured);
    const confirm=vi.fn().mockReturnValueOnce(false).mockReturnValueOnce(true);
    vi.stubGlobal("confirm",confirm);
    await mount();
    await unlockCurrentConversation();
    const selectButtons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    expect(selectButtons).toHaveLength(2);
    await act(async()=>selectButtons[0].click());
    await act(async()=>selectButtons[1].click());
    await act(async()=>host.querySelector<HTMLButtonElement>('.composer button[aria-label="Compact model"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.composer [role="option"]')].find(button=>button.textContent?.includes("remote-model"))!.click());
    const compact=host.querySelector<HTMLButtonElement>(".composer-compact-submit")!;
    await act(async()=>compact.click());
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("Remote service"));
    expect(api.compact).not.toHaveBeenCalled();
    await act(async()=>compact.click());
    expect(api.compact).toHaveBeenCalledWith("first",["first-message","second-message"],"remote","remote-model");
  });

  it("uses the chosen Compact model without changing the conversation model", async () => {
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"second-message",role:"assistant",content:"Response"});
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?source:second));
    vi.mocked(api.settings).mockResolvedValue({...settingsFixture,providers:[...settingsFixture.providers,{
      ...settingsFixture.providers[0],id:"other",name:"Other provider",kind:"openai",local:false,
      models:["other-model"],model_names:{"other-model":"Human-readable name"},default_model:"other-model",
    }]});
    vi.mocked(api.compact).mockResolvedValue(source);
    await mount();
    const buttons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>buttons[0].click());
    await act(async()=>buttons[1].click());
    const compactPicker=host.querySelector<HTMLButtonElement>('.composer button[aria-label="Compact model"]')!;
    expect(compactPicker.textContent).toContain("Ollama · old-model");
    await act(async()=>compactPicker.click());
    expect(host.querySelector('.composer .model-picker-default')).toBeNull();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.composer [role="option"]')].find(button=>button.textContent?.includes("Human-readable name"))!.click());
    expect(compactPicker.textContent).toContain("Other provider · Human-readable name");
    expect(host.querySelector<HTMLButtonElement>('.composer button[aria-label="Provider and model"]')).toBeNull();
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    expect(api.compact).toHaveBeenCalledWith("first",["first-message","second-message"],"other","other-model");
  });

  it("uses the composer for Compact without losing a message draft", async () => {
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"second-message",role:"assistant",content:"A longer response"});
    vi.mocked(api.load).mockResolvedValue(source);
    await mount();
    await act(async()=>{
      const input=host.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(input,"Unsent question");
      input.dispatchEvent(new Event("input",{bubbles:true}));
    });
    const selectButtons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>selectButtons[0].click());
    expect(host.querySelector(".compact-bar")).toBeNull();
    expect(host.querySelector(".composer textarea")).toBeNull();
    expect(host.querySelector(".composer-compact-summary")?.textContent).toContain("Choose the other end");
    expect(host.querySelector<HTMLButtonElement>(".composer-compact-submit")?.disabled).toBe(true);
    await act(async()=>selectButtons[1].click());
    expect(host.querySelector(".composer-compact-summary")?.textContent).toContain("2 messages · ~");
    expect(host.querySelector(".composer-compact-summary")?.textContent).toContain("tokens");
    expect(host.querySelector<HTMLButtonElement>(".composer-compact-submit")?.disabled).toBe(false);
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-cancel")!.click());
    expect(host.querySelector<HTMLTextAreaElement>(".composer textarea")?.value).toBe("Unsent question");
    expect(host.querySelector<HTMLButtonElement>(".send-primary")?.textContent).toBe("Send");
  });

  it("keeps Compact running when another chat is selected", async () => {
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"second-message",role:"assistant",content:"Response"});
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?source:second));
    const pending=deferred<Conversation>();
    vi.mocked(api.compact).mockReturnValue(pending.promise);
    await mount();
    const buttons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>buttons[0].click());
    await act(async()=>buttons[1].click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    expect(api.compact).toHaveBeenCalledOnce();
    await clickConversation("Second conversation");
    expect(api.stop).not.toHaveBeenCalled();
    expect([...host.querySelectorAll<HTMLElement>(".conversation-row")].find(row=>row.textContent?.includes("First conversation"))?.querySelector('[aria-label="Generating response"]')).not.toBeNull();
    await act(async()=>generationHarness.handler?.({conversation_id:"compact:first",kind:"content",delta:"Background summary"}));
    await clickConversation("First conversation");
    expect(host.querySelector(".message-summary")?.textContent).toContain("Background summary");
    expect(host.querySelector<HTMLButtonElement>(".composer-compact-submit")?.textContent).toBe("Stop");
    await clickConversation("Second conversation");
    await act(async()=>pending.resolve({...source,title:"Compacted in background"}));
    expect(host.querySelector<HTMLInputElement>(".title-input")?.value).toBe("Second conversation");
  });

  it("streams Compact as a Summary card with live speed and keeps the final speed", async () => {
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"second-message",role:"assistant",content:"Response"});
    const completed=structuredClone(source);
    completed.messages=[{
      ...source.messages[1],id:"summary-message",role:"summary",content:"Compact summary.",reasoning:"Short reasoning",
      source_message_ids:["first-message","second-message"],input_tokens:12,output_tokens:7,tokens_per_second:7.5,
    },...source.messages.map(message=>({...message,state:"compacted" as const}))];
    let finished=false;
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?(finished?completed:source):second));
    const pending=deferred<Conversation>();
    vi.mocked(api.compact).mockReturnValue(pending.promise);
    await mount();
    const buttons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>buttons[0].click());
    await act(async()=>buttons[1].click());
    expect(host.querySelector('[data-message-id="first-message"]')).not.toBeNull();
    expect(host.querySelector('[data-message-id="second-message"]')).not.toBeNull();
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    expect(host.querySelector('[data-message-id="compact-stream"]')?.textContent).toContain("Summary");
    expect(host.querySelector('[data-message-id="first-message"]')).toBeNull();
    expect(host.querySelector('[data-message-id="second-message"]')).toBeNull();
    await act(async()=>{generationHarness.handler?.({conversation_id:"compact:first",kind:"reasoning",delta:"Short reasoning"});generationHarness.handler?.({conversation_id:"compact:first",kind:"content",delta:"Compact "})});
    await act(async()=>{vi.advanceTimersByTime(1000);generationHarness.handler?.({conversation_id:"compact:first",kind:"content",delta:"summary."})});
    const preview=host.querySelector('[data-message-id="compact-stream"]');
    expect(preview?.textContent).toContain("Compact summary.");
    expect(preview?.textContent).toMatch(/\d+\.\d tok\/s/);
    finished=true;
    await act(async()=>pending.resolve(completed));
    expect(host.querySelector('[data-message-id="compact-stream"]')).toBeNull();
    expect(host.querySelector('[data-message-id="summary-message"]')?.textContent).toContain("7.5 tok/s");
    const inputCharacters=source.messages.reduce((sum,message)=>sum+[...message.content].length,0);
    expect(host.querySelector('[data-message-id="summary-message"] header')?.textContent).toContain(`${inputCharacters} → 16 chars`);
  });

  it("replaces rejected Compact text and reasoning before a quality retry", async () => {
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"second-message",role:"assistant",content:"Detailed response"});
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?source:second));
    const pending=deferred<Conversation>();
    vi.mocked(api.compact).mockReturnValue(pending.promise);
    await mount();
    const buttons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>buttons[0].click());
    await act(async()=>buttons[1].click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    await act(async()=>{
      generationHarness.handler?.({conversation_id:"compact:first",kind:"reasoning",delta:"Rejected reasoning"});
      generationHarness.handler?.({conversation_id:"compact:first",kind:"content",delta:"Rejected abstract"});
    });
    expect(host.querySelector('[data-message-id="compact-stream"]')?.textContent).toContain("Rejected abstract");
    await act(async()=>{
      generationHarness.handler?.({conversation_id:"compact:first",kind:"content-reset",delta:""});
      generationHarness.handler?.({conversation_id:"compact:first",kind:"reasoning-reset",delta:""});
      generationHarness.handler?.({conversation_id:"compact:first",kind:"content",delta:"Detailed handoff"});
    });
    const preview=host.querySelector('[data-message-id="compact-stream"]')?.textContent;
    expect(preview).toContain("Detailed handoff");
    expect(preview).not.toContain("Rejected");
    await act(async()=>pending.resolve(source));
  });

  it("restores the selected messages when Compact is stopped", async () => {
    const source=structuredClone(first);
    source.messages.push({...source.messages[0],id:"second-message",role:"assistant",content:"Response"});
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?source:second));
    const pending=deferred<Conversation>();
    vi.mocked(api.compact).mockReturnValue(pending.promise);
    await mount();
    const buttons=[...host.querySelectorAll<HTMLButtonElement>(".message-actions button")].filter(button=>button.textContent==="Compact");
    await act(async()=>buttons[0].click());
    await act(async()=>buttons[1].click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    expect(host.querySelector('[data-message-id="first-message"]')).toBeNull();
    await act(async()=>host.querySelector<HTMLButtonElement>(".composer-compact-submit")!.click());
    expect(api.stop).toHaveBeenCalledWith("compact:first");
    await act(async()=>pending.reject(new Error("Generation stopped")));
    expect(host.querySelector('[data-message-id="compact-stream"]')).toBeNull();
    expect(host.querySelector('[data-message-id="first-message"]')).not.toBeNull();
    expect(host.querySelector('[data-message-id="second-message"]')).not.toBeNull();
  });
});
