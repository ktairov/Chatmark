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

describe("task schedule control layout",()=>{
  it("gives repeat, time and minute inputs identical dimensions and typography",()=>{
    const rule=styles.match(/\.task-form \.task-calendar input,\s*\.task-form \.task-calendar select\s*\{([^}]+)\}/)[1];
    for(const declaration of ["height: 36px","min-height: 36px","padding: 0 10px","border-radius: 8px","font-size: 12px","line-height: normal","color: var(--text)"]){
      expect(rule).toContain(declaration);
    }
    const label=[...styles.matchAll(/\.task-calendar label\s*\{([^}]+)\}/g)].at(-1)[1];
    expect(label).toContain("grid-template-rows: auto 36px");
    expect(label).toContain("align-content: start");
  });
  it("replaces the native select appearance with the shared settings chevron",()=>{
    const rule=[...styles.matchAll(/\.task-calendar select\s*\{([^}]+)\}/g)].at(-1)[1];
    expect(rule).toContain("appearance: none");
    expect(rule).toContain("padding-right: 30px");
    expect(rule).toContain("background-image: linear-gradient");
    expect(rule).toContain("var(--muted)");
  });
});
