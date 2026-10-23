// @vitest-environment jsdom
import { readFileSync } from "node:fs";
import { expect, it } from "vitest";

it("disables native anchoring when catalog rows change below the search bar",()=>{
  const style=document.createElement("style");style.textContent=readFileSync("src/provider-settings.css","utf8");document.head.append(style);
  const panel=document.createElement("div");panel.className="provider-details";document.body.append(panel);
  try {expect(getComputedStyle(panel).getPropertyValue("overflow-anchor")).toBe("none");expect(getComputedStyle(panel).scrollbarGutter).toBe("stable");}
  finally {panel.remove();style.remove();}
});

it("uses the same border-box height for the model dropdown and Test button", () => {
  const style=document.createElement("style");style.textContent=readFileSync("src/provider-settings.css","utf8");document.head.append(style);
  const row=document.createElement("div");row.className="provider-model-choice";
  const select=document.createElement("select");const button=document.createElement("button");button.className="provider-test";row.append(select,button);document.body.append(row);
  try {expect(getComputedStyle(select).height).toBe("36px");expect(getComputedStyle(button).height).toBe("36px");expect(getComputedStyle(select).boxSizing).toBe("border-box");expect(getComputedStyle(button).boxSizing).toBe("border-box");}
  finally{row.remove();style.remove();}
});

it("centers account icons despite the generic inline-flex button style", () => {
  const style = document.createElement("style");
  style.textContent = readFileSync("src/chatgpt-account.css", "utf8");
  document.head.append(style);
  const actions = document.createElement("div");
  actions.className = "chatgpt-account-actions";
  const button = document.createElement("button");
  button.className = "icon";
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  button.append(svg); actions.append(button); document.body.append(actions);
  try {
    const computed = getComputedStyle(button);
    expect(computed.display).toBe("grid");
    expect(computed.placeItems).toBe("center");
    expect(computed.width).toBe("32px");
    expect(computed.height).toBe("32px");
    expect(computed.padding).toBe("0px");
    expect(getComputedStyle(svg).display).toBe("block");
  } finally { actions.remove(); style.remove(); }
});
