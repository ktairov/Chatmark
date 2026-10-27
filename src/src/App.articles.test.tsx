// @vitest-environment jsdom
import { host, first, mount, toolHarness } from "./test/appHarness";
import { act } from "react";
import { expect, it, vi } from "vitest";
import { api } from "./api";
import { conversationFixture } from "./test/fixtures";

const article={...conversationFixture("article","Detailed findings"),folder:"Articles",article_source:{conversation_id:"first",message_id:"answer"}};
const source={...first,messages:[...first.messages,{...first.messages[0],id:"answer",role:"assistant" as const,content:"Your article is saved."}]};

it("restores article cards from metadata, exports Markdown and opens the article and its source",async()=>{
  vi.mocked(api.list).mockResolvedValue([source,article]);
  vi.mocked(api.load).mockImplementation(async id=>id===article.id?article:source);
  vi.mocked(api.chooseExportFolder).mockResolvedValue("/exports");
  vi.mocked(api.exportArticle).mockResolvedValue("/exports/article.md");
  await mount();
  const card=host.querySelector<HTMLElement>('[aria-label="Article: Detailed findings"]')!;
  expect(card.textContent).toContain("Articles");
  await act(async()=>[...card.querySelectorAll("button")].find(button=>button.textContent==="Export Markdown")!.click());
  expect(api.exportArticle).toHaveBeenCalledWith("article","/workspace/one","/exports");
  expect(card.querySelector('[role="status"]')?.textContent).toBe("Exported to /exports/article.md");
  await act(async()=>[...card.querySelectorAll("button")].find(button=>button.textContent==="Open")!.click());
  expect(api.load).toHaveBeenLastCalledWith("article");
  const back=[...host.querySelectorAll<HTMLButtonElement>(".conversation-meta button")].find(button=>button.textContent==="Source conversation")!;
  await act(async()=>back.click());
  expect(api.load).toHaveBeenLastCalledWith("first");
});

it("refreshes created articles without switching the current conversation and ignores another workspace",async()=>{
  vi.mocked(api.list).mockResolvedValue([source]);
  vi.mocked(api.load).mockResolvedValue(source);
  await mount();
  vi.mocked(api.list).mockClear();
  const event={conversation_id:"first",workspace_root:"/workspace/other",message_id:"answer",call_id:"created",name:"create_article",target:"Detailed findings",status:"completed" as const};
  await act(async()=>toolHarness.handler?.(event));
  expect(api.list).not.toHaveBeenCalled();
  vi.mocked(api.list).mockResolvedValue([source,article]);
  await act(async()=>toolHarness.handler?.({...event,workspace_root:"/workspace/one"}));
  expect(api.list).toHaveBeenCalledOnce();
  expect(host.querySelector('[aria-label="Article: Detailed findings"]')).not.toBeNull();
  expect(api.load).toHaveBeenCalledTimes(1);
});
