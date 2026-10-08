// @vitest-environment jsdom
import { act, useState } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { TagEditor, tagCatalog, tagSearchValues } from "./TagEditor";

let host: HTMLDivElement;
let root: Root;
let current: string[];

function Harness() {
  const [tags, setTags] = useState<string[]>(["work"]);
  current = tags;
  return <TagEditor tags={tags} catalog={["work", "Research"]} onChange={setTags}/>;
}

beforeEach(async () => {
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
  host = document.createElement("div"); document.body.append(host); root = createRoot(host);
  await act(async () => root.render(<Harness/>));
});
afterEach(async () => { await act(async () => root.unmount()); host.remove(); });

describe("tags", () => {
  it("recognizes case-insensitive tag queries with spaces in names", () => {
    expect(tagSearchValues("  TAG: Value Investing  ")).toEqual(["Value Investing"]);
    expect(tagSearchValues("tag:Research, Value Investing, research")).toEqual(["Research", "Value Investing"]);
    expect(tagSearchValues("tag:")).toEqual([]);
    expect(tagSearchValues("Value Investing")).toBeNull();
  });
  it("counts tags across conversations once per conversation, ignoring case", () => {
    expect(tagCatalog([{ tags: ["Work", "work", "Research"] }, { tags: ["WORK"] }]))
      .toEqual([{ name: "Research", count: 1 }, { name: "Work", count: 2 }]);
  });
  it("attaches an existing tag, creates a new one, and removes it", async () => {
    await act(async () => host.querySelector<HTMLButtonElement>(".tag-suggestions button")!.click());
    expect(current).toEqual(["work", "Research"]);
    const input = host.querySelector<HTMLInputElement>('input[aria-label="New or existing tag"]')!;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, "new-tag");
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => host.querySelector<HTMLButtonElement>(".tag-editor-add button")!.click());
    expect(current).toEqual(["work", "Research", "new-tag"]);
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Remove new-tag from conversation"]')!.click());
    expect(current).toEqual(["work", "Research"]);
  });
});
