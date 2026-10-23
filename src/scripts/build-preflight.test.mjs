import assert from "node:assert/strict";
import { test } from "node:test";
import { runningBuildTargets } from "./build-preflight.mjs";

test("detects only exact build executables, including paths with spaces", () => {
  const binary = "/Projects/Chatmark App/target/Chatmark.app/Contents/MacOS/chatmark";
  const processes = `  123 ${binary}\n124 ${binary}-helper\n125 /Applications/Chatmark.app/Contents/MacOS/chatmark\n126 /usr/bin/node\n127 /Projects/release/chatmark\n`;
  assert.deepEqual(runningBuildTargets(processes, [binary, "/Projects/release/chatmark"]), [123, 127]);
});

test("does not stop builds for unrelated processes or an empty process list", () => {
  assert.deepEqual(runningBuildTargets("", ["/Projects/Chatmark/chatmark"]), []);
  assert.deepEqual(runningBuildTargets("123 /Applications/Other.app/Contents/MacOS/chatmark\ninvalid", ["/Projects/Chatmark/chatmark"]), []);
});
