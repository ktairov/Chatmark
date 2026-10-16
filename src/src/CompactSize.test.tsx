import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import { CompactSize, compactSourceCharacters } from "./CompactSize";
import { conversationFixture } from "./test/fixtures";

it("counts source characters including Unicode without unrelated messages", () => {
  const base = conversationFixture("chat", "Compact test").messages[0];
  const sources = [{...base, id:"first", content:"A😀"}, {...base, id:"second", content:"123"}];
  expect(compactSourceCharacters(sources, {...base, source_message_ids:["first"]})).toBe(2);
  expect(compactSourceCharacters(sources, {...base, source_message_ids:["first", "second"]})).toBe(5);
});
it("does not show a misleading input size if a source is missing", () => {
  const base = conversationFixture("chat", "Compact test").messages[0];
  expect(compactSourceCharacters([], {...base, source_message_ids:["missing"]})).toBeUndefined();
  expect(compactSourceCharacters([], {...base, source_message_ids:[]})).toBeUndefined();
});
it("shows before and after sizes and a non-guaranteed retention percentage", () => {
  const html = renderToStaticMarkup(<CompactSize input={100} content="Summary"/>);
  expect(html).toContain("100 → 7 chars");
  expect(html).toContain("7% of source text length retained");
});
