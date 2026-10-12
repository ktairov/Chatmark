import { readFileSync } from "node:fs";
import { expect, it } from "vitest";

const styles = readFileSync(new URL("./generation-activity.css", import.meta.url), "utf8");
it("centers activity and speed in the shared footer without vertical activity margins", () => {
  const footer = styles.match(/\.message-main \.message-footer\s*\{([^}]+)\}/)[1];
  expect(footer).toContain("align-items: center");
  expect(footer).toContain("height: auto");
  const activity = styles.match(/\.message-footer \.generation-activity\s*\{([^}]+)\}/)[1];
  expect(activity).toContain("margin: 0");
  expect(activity).toContain("min-width: 0");
  expect(activity).toContain("flex: 1");
  expect(styles).toContain(".message-footer .generation-speed { white-space: nowrap; }");
});
