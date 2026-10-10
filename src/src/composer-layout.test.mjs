import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";

const styles = readFileSync(new URL("./styles.css", import.meta.url), "utf8");

describe("composer alignment", () => {
  const rules = (selector) => [...styles.matchAll(/([^{}]+)\{([^{}]*)\}/g)]
    .filter(match => match[1].trim() === selector)
    .map(match => match[2]).join("\n");

  it("aligns the composer with message text instead of the avatar column", () => {
    expect(rules(".message")).toContain("grid-template-columns: var(--message-avatar-width) minmax(0, 1fr)");
    expect(rules(".message")).toContain("gap: var(--message-column-gap)");
    expect(rules(".composer-wrap")).toContain("padding-left: calc(var(--conversation-gutter) + var(--message-avatar-width) + var(--message-column-gap))");
  });

  it("uses the same right gutter for messages and the composer", () => {
    for (const selector of [".messages", ".composer-wrap"]) {
      expect(rules(selector)).toContain("padding-right: var(--conversation-gutter)");
    }
    expect(styles).toContain(".conversation-pane { --conversation-gutter: 13px; }");
  });
});
