// @vitest-environment jsdom
import { readFileSync } from "node:fs";
import { expect, it } from "vitest";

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
