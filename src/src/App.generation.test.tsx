// @vitest-environment jsdom
import { host, first, second, mount, clickConversation, unlockCurrentConversation, menuHarness, generationHarness, toolHarness } from "./test/appHarness";
import { act } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api, type ToolActivity } from "./api";
import { deferred, settingsFixture } from "./test/fixtures";
import type { Conversation } from "./model";

afterEach(()=>vi.restoreAllMocks());


describe("application generation", () => {
  it("recounts visible Unicode characters after resets without restarting a retained stream's clock",async()=>{
    let now=1000;
    vi.spyOn(performance,"now").mockImplementation(()=>now);
    const pending=deferred<Conversation>();
    vi.mocked(api.generate).mockReturnValue(pending.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".send-actions-menu button")].find(button=>button.textContent?.includes("Continue reply"))!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    for(const [time,kind,delta,tokens] of [
      [1000,"content","12345678901234567890",5],
      [2000,"content-reset","",null],
      [3000,"content","Done",1],
      [4000,"status","Generating response…",1],
      [5000,"reasoning","💡💡💡💡",2],
      [6000,"content-reset","OK",2],
      [7000,"reasoning-reset","💡",1],
    ] as const){
      now=time;
      await act(async()=>generationHarness.handler?.({conversation_id:"first",kind,delta}));
      expect(host.querySelector(".generation-speed")?.getAttribute("title")??null).toBe(tokens===null?null:`${tokens} generated tokens`);
    }
    expect(host.querySelector(".generation-speed")?.textContent).toBe("0.3 tok/s");
    await act(async()=>pending.resolve(first));
  });

  it("shows a live ChatGPT rate and replaces it with the reported final rate", async () => {
    vi.mocked(api.settings).mockResolvedValue({...settingsFixture,providers:[{
      ...settingsFixture.providers[0],kind:"chatgpt",local:false,
    }]});
    const pending=deferred<Conversation>();
    vi.mocked(api.generate).mockReturnValue(pending.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.textContent?.includes("Continue reply"))!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    await act(async()=>generationHarness.handler?.({conversation_id:"first",kind:"content",delta:"A streamed answer."}));
    expect(host.querySelector(".generation-speed")?.textContent).toMatch(/^\d+\.\d tok\/s$/);
    const completed={...first,messages:[...first.messages,{...first.messages[0],id:"answer",role:"assistant" as const,content:"A streamed answer.",output_tokens:80,tokens_per_second:20}]};
    await act(async()=>pending.resolve(completed));
    expect(host.querySelector(".generation-speed")?.textContent).toBe("20.0 tok/s");
  });

  it("does not resynchronize native menus for each streamed text chunk", async () => {
    await mount();
    const pending=deferred<Conversation>();
    vi.mocked(api.generate).mockReturnValue(pending.promise);
    await act(async()=>menuHarness.handler?.("chatmark.conversation.trash"));
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".modal-footer button")].find(button=>button.textContent==="Cancel")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.textContent?.includes("Continue reply"))!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    vi.mocked(api.updateMenu).mockClear();
    for(let index=0;index<4;index++)await act(async()=>generationHarness.handler?.({conversation_id:"first",kind:"content",delta:"Live response. "}));
    expect(api.updateMenu).not.toHaveBeenCalled();
    expect(host.querySelector(".toast")).toBeNull();
    await act(async()=>pending.resolve(first));
  });

  it("keeps streaming reasoning, status and tools at the same scroll end", async () => {
    const pending=deferred<Conversation>();
    vi.mocked(api.generate).mockReturnValue(pending.promise);
    await mount();
    const messages=host.querySelector<HTMLElement>(".messages")!;
    let height=1000;
    Object.defineProperty(messages,"scrollHeight",{get:()=>height,configurable:true});
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.textContent?.includes("Continue reply"))!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(messages.dataset.streaming).toBe("true");
    expect(messages.scrollTop).toBe(height);
    for(const chunk of [
      {kind:"reasoning",delta:"Planning a response. "},
      {kind:"status",delta:"Generating response…"},
      {kind:"reasoning",delta:"Checking the result. "},
      {kind:"status",delta:"Reading page…"},
      {kind:"content",delta:"The result is ready. "},
    ] as const){
      height+=30;
      await act(async()=>generationHarness.handler?.({conversation_id:"first",...chunk}));
      expect(messages.scrollTop).toBe(height);
    }
    height+=40;
    await act(async()=>toolHarness.handler?.({conversation_id:"first",workspace_root:settingsFixture.workspace_root,message_id:"answer",call_id:"call",name:"read_web_page",target:"https://example.com",status:"started"}));
    expect(messages.scrollTop).toBe(height);
    await act(async()=>pending.resolve(first));
    expect(messages.dataset.streaming).toBe("false");
  });

  it("shows accessed files and pages without mixing activity between chats", async () => {
    const firstWithReply=structuredClone(first);
    firstWithReply.messages.push({...firstWithReply.messages[0],id:"first-reply",role:"assistant",content:"First reply"});
    const secondWithReply=structuredClone(second);
    secondWithReply.messages.push({...secondWithReply.messages[0],id:"second-reply",role:"assistant",content:"Second reply"});
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="second"?secondWithReply:firstWithReply));
    await mount();
    const file:ToolActivity={conversation_id:"first",workspace_root:settingsFixture.workspace_root,message_id:"first-reply",call_id:"file-1",name:"read_file",target:"Research/report.md",status:"started",arguments:{path:"Research/report.md",start_line:1}};
    await act(async()=>toolHarness.handler?.(file));
    expect(host.querySelector('[data-message-id="first-reply"] .tool-activity-row')?.textContent).toContain("Research/report.md");
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="first-reply"] .tool-activity-panel')?.open).toBe(false);
    expect(host.querySelector(".composer-wrap .tool-activity-panel")).toBeNull();
    expect(host.querySelector('[data-message-id="first-reply"] .tool-activity-row [aria-label="Running tool"]')).not.toBeNull();
    await act(async()=>toolHarness.handler?.({...file,status:"completed",summary:"12 lines returned · 50 total"}));
    expect(host.querySelector('[aria-label="Completed"]')).not.toBeNull();
    const fileRow=host.querySelector<HTMLElement>('[data-message-id="first-reply"] .tool-activity-row')!;
    expect(fileRow.children[1].getAttribute("aria-label")).toBe("Completed");
    await act(async()=>fileRow.click());
    expect(host.querySelector('[data-message-id="first-reply"] .tool-activity-details')?.textContent).toContain("Research/report.md");
    expect(host.querySelector('[data-message-id="first-reply"] .tool-activity-details')?.textContent).toContain("12 lines returned");
    const page:ToolActivity={conversation_id:"second",workspace_root:settingsFixture.workspace_root,message_id:"second-reply",call_id:"page-1",name:"read_web_page",target:"https://example.com/article",status:"failed",arguments:{url:"https://example.com/article"},error:"Web page returned HTTP 403."};
    await act(async()=>toolHarness.handler?.(page));
    expect(host.querySelector(".tool-activity-panel")?.textContent).not.toContain("example.com");
    await clickConversation("Second conversation");
    expect(host.querySelector('[data-message-id="second-reply"] .tool-activity-panel')?.textContent).toContain("https://example.com/article");
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="second-reply"] .tool-activity-panel')?.open).toBe(false);
    expect(host.querySelector(".tool-activity-panel")?.textContent).not.toContain("Research/report.md");
    expect(host.querySelector('[aria-label="Failed"]')).not.toBeNull();
    await act(async()=>host.querySelector<HTMLElement>('[data-message-id="second-reply"] .tool-activity-panel summary')!.click());
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="second-reply"] .tool-activity-panel')?.open).toBe(true);
    await act(async()=>host.querySelector<HTMLElement>('[data-message-id="second-reply"] .tool-activity-row')!.click());
    expect(host.querySelector('[data-message-id="second-reply"] .tool-activity-error')?.textContent).toBe("Web page returned HTTP 403.");
  });

  it("shows file tool activity below a streaming reply and keeps it with the completed reply", async () => {
    const pending=deferred<Conversation>();
    vi.mocked(api.generate).mockReturnValue(pending.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.generate).toHaveBeenCalledWith("first");
    const event:ToolActivity={conversation_id:"first",workspace_root:settingsFixture.workspace_root,message_id:"new-reply",call_id:"search-1",name:"search_files",target:"report",status:"started"};
    await act(async()=>toolHarness.handler?.(event));
    expect(host.querySelector('[data-message-id="stream"] .tool-activity-panel')?.textContent).toContain("report");
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="stream"] .tool-activity-panel')?.open).toBe(true);
    const completed=structuredClone(first);
    completed.messages.push({...completed.messages[0],id:"new-reply",role:"assistant",content:"Found it"});
    await act(async()=>pending.resolve(completed));
    expect(host.querySelector('[data-message-id="new-reply"] .tool-activity-panel')?.textContent).toContain("report");
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="new-reply"] .tool-activity-panel')?.open).toBe(false);
  });

  it("retains all twenty-five tool activities allowed for one answer",async()=>{
    const loaded=structuredClone(first);loaded.messages.push({...loaded.messages[0],id:"budget-reply",role:"assistant",content:"Results"});
    vi.mocked(api.load).mockResolvedValue(loaded);await mount();
    await act(async()=>{for(let index=0;index<25;index++)toolHarness.handler?.({conversation_id:"first",workspace_root:settingsFixture.workspace_root,message_id:"budget-reply",call_id:`call-${index}`,name:"read_file",target:`file-${index}.txt`,status:"completed",summary:"Read file"})});
    const rows=host.querySelectorAll('[data-message-id="budget-reply"] .tool-activity-row');
    expect(rows).toHaveLength(25);expect(rows[0].textContent).toContain("file-0.txt");expect(rows[24].textContent).toContain("file-24.txt");
  });

  it("keeps the last selected chat when an older load finishes later", async () => {
    await mount();
    const slow = deferred<Conversation>();
    const fast = deferred<Conversation>();
    vi.mocked(api.load).mockImplementation((id) =>
      id === "first" ? slow.promise : fast.promise,
    );
    await clickConversation("First conversation");
    await clickConversation("Second conversation");
    await act(async () => fast.resolve(second));
    await act(async () => slow.resolve(first));
    expect(host.querySelector(".markdown")?.textContent).toContain(
      "Body of Second conversation",
    );
    expect(localStorage.getItem("chatmark-active-conversation")).toBe("second");
  });

  it("keeps a reply running after switching chats and updates its sidebar indicator", async () => {
    const pending=deferred<Conversation>();
    const checkpoint={...first,messages:[...first.messages,{...first.messages[0],id:"partial-response",role:"assistant" as const,content:"Background reply",interrupted:true}]};
    let checkpointSaved=false;
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"&&checkpointSaved?checkpoint:id==="first"?first:second));
    vi.mocked(api.generate).mockReturnValue(pending.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.generate).toHaveBeenCalledWith("first");
    await clickConversation("Second conversation");
    expect(api.stop).not.toHaveBeenCalled();
    const firstRow=[...host.querySelectorAll<HTMLElement>(".conversation-row")].find(row=>row.textContent?.includes("First conversation"))!;
    const indicator=firstRow.querySelector('[aria-label="Generating response"]');
    expect(indicator).not.toBeNull();
    checkpointSaved=true;
    await act(async()=>{generationHarness.handler?.({conversation_id:"first",kind:"content",delta:"Background reply"})});
    expect(firstRow.querySelector('[aria-label="Generating response"]')).toBe(indicator);
    expect(host.querySelector<HTMLInputElement>(".title-input")?.value).toBe("Second conversation");
    expect(host.querySelector(".messages")?.textContent).toContain("Body of Second conversation");
    expect(host.querySelector(".messages")?.textContent).not.toContain("Background reply");
    await clickConversation("First conversation");
    expect(firstRow.querySelector('[aria-label="Generating response"]')).toBe(indicator);
    expect(host.querySelector(".messages")?.textContent).toContain("Background reply");
    expect(host.querySelectorAll(".message-assistant")).toHaveLength(1);
    await clickConversation("Second conversation");
    expect(firstRow.querySelector('[aria-label="Generating response"]')).toBe(indicator);
    await act(async()=>pending.resolve({...first,title:"Finished in background"}));
    expect(firstRow.querySelector('[aria-label="Generating response"]')).toBeNull();
    expect(host.querySelector<HTMLInputElement>(".title-input")?.value).toBe("Second conversation");
  });

  it("runs two chats at once and Stop only targets the selected chat", async () => {
    const firstReply=deferred<Conversation>();
    const secondReply=deferred<Conversation>();
    vi.mocked(api.generate).mockImplementation(id=>id==="first"?firstReply.promise:secondReply.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    await clickConversation("Second conversation");
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.generate).toHaveBeenCalledWith("first");
    expect(api.generate).toHaveBeenCalledWith("second");
    expect(host.querySelectorAll('[aria-label="Generating response"]')).toHaveLength(2);
    await act(async()=>{generationHarness.handler?.({conversation_id:"first",kind:"content",delta:"First stream"});generationHarness.handler?.({conversation_id:"second",kind:"content",delta:"Second stream"})});
    expect(host.querySelector(".messages")?.textContent).toContain("Second stream");
    expect(host.querySelector(".messages")?.textContent).not.toContain("First stream");
    await act(async()=>generationHarness.handler?.({conversation_id:"first",kind:"status",delta:"Restoring connection · 1/2"}));
    expect(host.querySelector(".messages")?.textContent).not.toContain("Restoring connection");
    await clickConversation("First conversation");
    expect(host.querySelector(".messages")?.textContent).toContain("First stream");
    expect(host.querySelector(".generation-activity")?.textContent).toContain("Restoring connection · 1/2");
    expect(host.querySelector(".markdown")?.textContent).not.toContain("Restoring connection");
    await act(async()=>generationHarness.handler?.({conversation_id:"first",kind:"status",delta:""}));
    expect(host.querySelector(".generation-activity")?.textContent).toBe("Generating response…");
    await act(async()=>{generationHarness.handler?.({conversation_id:"first",kind:"content-reset",delta:""});generationHarness.handler?.({conversation_id:"first",kind:"content",delta:"Completed answer"})});
    expect(host.querySelector(".messages")?.textContent).toContain("Completed answer");
    expect(host.querySelector(".messages")?.textContent).not.toContain("First stream");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Stop generation"]')!.click());
    expect(api.stop).toHaveBeenCalledWith("first");
    expect(api.stop).not.toHaveBeenCalledWith("second");
    await act(async()=>firstReply.resolve(first));
    expect(host.querySelectorAll('[aria-label="Generating response"]')).toHaveLength(1);
    await clickConversation("Second conversation");
    expect(host.querySelector(".messages")?.textContent).toContain("Second stream");
    await act(async()=>secondReply.resolve(second));
    expect(host.querySelectorAll('[aria-label="Generating response"]')).toHaveLength(0);
  });

  it("keeps an encrypted background reply unlocked until it finishes, then locks it", async () => {
    const encrypted={...first,encrypted:true};
    const pending=deferred<Conversation>();
    vi.mocked(api.list).mockResolvedValue([encrypted,second]);
    vi.mocked(api.unlock).mockResolvedValue(encrypted);
    vi.mocked(api.generate).mockReturnValue(pending.promise);
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?encrypted:second));
    await mount();
    await unlockCurrentConversation();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    await clickConversation("Second conversation");
    expect(api.stop).not.toHaveBeenCalled();
    expect(api.lock).not.toHaveBeenCalledWith("first");
    await act(async()=>pending.resolve(encrypted));
    expect(api.lock).toHaveBeenCalledWith("first");
  });

  it("does not duplicate a continued reply when returning to its running chat", async () => {
    const answered={...first,messages:[...first.messages,{...first.messages[0],id:"answer",role:"assistant" as const,content:"Original"}]};
    const checkpoint={...answered,messages:answered.messages.map(message=>message.id==="answer"?{...message,content:"Original more",interrupted:true}:message)};
    const pending=deferred<Conversation>();
    let checkpointSaved=false;
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"?(checkpointSaved?checkpoint:answered):second));
    vi.mocked(api.continueReply).mockReturnValue(pending.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(api.continueReply).toHaveBeenCalledWith("first","answer");
    const activity:ToolActivity={conversation_id:"first",workspace_root:settingsFixture.workspace_root,message_id:"answer",call_id:"continue-file",name:"read_file",target:"notes.md",status:"started"};
    await act(async()=>toolHarness.handler?.(activity));
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="answer"] .tool-activity-panel')?.open).toBe(true);
    await clickConversation("Second conversation");
    checkpointSaved=true;
    await act(async()=>generationHarness.handler?.({conversation_id:"first",kind:"content",delta:" more"}));
    await clickConversation("First conversation");
    expect(host.querySelectorAll(".message-assistant")).toHaveLength(1);
    expect(host.querySelector(".message-assistant")?.textContent).toContain("Original more");
    expect(host.querySelector(".message-assistant")?.textContent).not.toContain("Original more more");
    await act(async()=>pending.resolve(checkpoint));
    expect(host.querySelector<HTMLDetailsElement>('[data-message-id="answer"] .tool-activity-panel')?.open).toBe(false);
  });

  it("does not start generation when Stop is pressed during preparation", async () => {
    const pending=deferred<Conversation>();
    vi.mocked(api.save).mockReturnValue(pending.promise);
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    await act(async()=>pending.resolve(first));
    expect(api.generate).not.toHaveBeenCalled();
  });

  it("shows a saved partial answer after generation fails", async () => {
    const partial=structuredClone(first);
    partial.messages.push({...partial.messages[0],id:"partial",role:"assistant",content:"Partial answer",interrupted:true,error:"Connection lost"});
    let generationStarted=false;
    vi.mocked(api.generate).mockImplementation(async()=>{generationStarted=true;throw new Error("Connection lost")});
    vi.mocked(api.load).mockImplementation(async id=>structuredClone(id==="first"&&generationStarted?partial:id==="second"?second:first));
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    expect(host.querySelector(".messages")?.textContent).toContain("Partial answer");
    expect(api.load).toHaveBeenCalledWith("first");
  });

  it("collapses a long provider error and lets the user expand or dismiss it", async () => {
    const detail=`HTTP 404: ${"model-not-found/".repeat(80)}`;
    vi.mocked(api.generate).mockRejectedValue(new Error(detail));
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Send options"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.querySelector("strong")?.textContent==="Continue reply")!.click());
    await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
    const alert=host.querySelector<HTMLElement>('.toast[role="alert"]')!;
    expect(alert.textContent).toContain(detail);
    expect(alert.classList.contains("expanded")).toBe(false);
    const toggle=alert.querySelector<HTMLButtonElement>(".error-toast-toggle")!;
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    await act(async()=>toggle.click());
    expect(alert.classList.contains("expanded")).toBe(true);
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
    await act(async()=>toggle.click());
    expect(alert.classList.contains("expanded")).toBe(false);
    await act(async()=>alert.querySelector<HTMLButtonElement>('[aria-label="Dismiss error"]')!.click());
    expect(host.querySelector('.toast[role="alert"]')).toBeNull();
  });
});

it("shows the rounded recorded conversation cost before the theme toggle and restores it on navigation",async()=>{
  const pending=deferred<Conversation>();
  vi.mocked(api.generate).mockReturnValue(pending.promise);
  await mount();
  await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="Send options"]')!.click());
  await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.send-actions-menu button')].find(button=>button.textContent?.includes("Continue reply"))!.click());
  await act(async()=>host.querySelector<HTMLButtonElement>(".send-primary")!.click());
  const completed={...first,messages:[...first.messages,
    {...first.messages[0],id:"earlier-answer",role:"assistant" as const,state:"compacted" as const,cost:0.0012},
    {...first.messages[0],id:"earlier-summary",role:"summary" as const,cost:0.0024},
    {...first.messages[0],id:"priced-answer",role:"assistant" as const,content:"Completed report.",cost:0.0036,tokens_per_second:20}]};
  await act(async()=>pending.resolve(completed));
  expect(host.querySelector(".generation-cost")?.textContent).toBe("$0.007");
  expect(host.querySelector(".generation-cost")?.getAttribute("title")).toBe("Recorded conversation cost (USD)");
  expect(host.querySelector(".generation-cost")?.nextElementSibling?.classList.contains("theme-toggle")).toBe(true);
  expect(host.querySelector(".message-footer .generation-cost")).toBeNull();
  expect(host.querySelector(".generation-speed")?.textContent).toBe("20.0 tok/s");
  vi.mocked(api.load).mockImplementation(async id=>id===first.id?completed:second);
  await clickConversation(second.title);
  expect(host.querySelector(".generation-cost")).toBeNull();
  await clickConversation(first.title);
  expect(host.querySelector(".generation-cost")?.textContent).toBe("$0.007");
});
