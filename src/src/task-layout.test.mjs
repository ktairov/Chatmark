import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";

const styles=readFileSync(new URL("./scheduled-tasks.css",import.meta.url),"utf8");
describe("task status icon layout",()=>{
  it("keeps icons in a fixed non-shrinking column even with long titles",()=>{
    const rule=styles.match(/\.task-status-icon\s*\{([^}]+)\}/)[1];
    expect(rule).toContain("flex: 0 0 17px");
    expect(rule).toContain("width: 17px");
    expect(rule).toContain("height: 17px");
    expect(rule).toContain("place-items: center");
  });
});
