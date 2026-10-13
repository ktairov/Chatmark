import { expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { createElement } from "react";
import { conversationLink } from "./conversationLinks";
import { MarkdownContent } from "./MarkdownContent";

const id="3076ac2d-1d24-483a-bd2c-095a5a9ea3ca";
it("parses stable conversation/message IDs and encoded workspace paths",()=>{
  expect(conversationLink(`chatmark://conversation/${id}#message-one`)).toEqual({id,messageId:"message-one"});
  expect(conversationLink("History/royal%20titles-orc94ce.md")).toEqual({path:"History/royal titles-orc94ce.md",messageId:null});
  expect(conversationLink("./History/title.md#message-one")).toEqual({path:"History/title.md",messageId:"message-one"});
  expect(conversationLink("History/%F0%9F%91%91_royal.md")).toEqual({path:"History/👑_royal.md",messageId:null});
});
it.each(["../secret.md","%2e%2e/secret.md","/etc/secret.md","file:///etc/secret.md","https://example.com/article.md","javascript:alert(1)","//host/secret.md","History%2f..%2fsecret.md","History%5csecret.md","History/secret.md?download=1","History/secret.md#../other","chatmark://conversation/not-an-id","chatmark://conversation/3076ac2d-1d24-483a-bd2c-095a5a9ea3ca?workspace=other"])("rejects unsafe or non-conversation targets: %s",href=>{
  expect(conversationLink(href)).toBeNull();
});
it("links inline paths and a bold title with an explicit file association",()=>{
  const html=renderToStaticMarkup(createElement(MarkdownContent,{children:"**Royal titles** (file `History/royal_titles-orc94ce.md`)"}));
  expect(html).toContain('<a href="History/royal_titles-orc94ce.md"><strong>Royal titles</strong></a>');
  expect(html).toContain('<a href="History/royal_titles-orc94ce.md"><code>History/royal_titles-orc94ce.md</code></a>');
});
it("leaves fenced code, bare titles and code inside existing links unchanged",()=>{
  const html=renderToStaticMarkup(createElement(MarkdownContent,{children:"**Royal titles**\n\n```text\nHistory/file.md\n```\n\n[read `History/file.md`](History/file.md)"}));
  expect(html.match(/<a /g)).toHaveLength(1);
  expect(html).toContain("<strong>Royal titles</strong>");
});
