import { execFile } from "node:child_process";
import { promisify } from "node:util";
import path from "node:path";

const execute = promisify(execFile);

export function runningBuildTargets(output, targets) {
  const expected = new Set(targets.map(target => path.resolve(target)));
  return output.split("\n").flatMap(line => {
    const match = line.match(/^\s*(\d+)\s+(.+)$/);
    return match && expected.has(path.resolve(match[2].trim())) ? [Number(match[1])] : [];
  });
}

export async function assertAppNotRunning(projectRoot) {
  if (process.platform !== "darwin") return;
  const targets = [
    path.join(projectRoot, "src-tauri/target/release/chatmark"),
    path.join(projectRoot, "src-tauri/target/release/bundle/macos/Chatmark.app/Contents/MacOS/chatmark"),
  ];
  let stdout;
  try {
    ({ stdout } = await execute("/bin/ps", ["-axo", "pid=,comm="]));
  } catch {
    throw new Error("Cannot check whether Chatmark is running. Close Chatmark before rebuilding its application bundle.");
  }
  if (runningBuildTargets(stdout, targets).length) {
    throw new Error("Chatmark is running from the build output. Quit it before rebuilding and keep it closed until the build finishes. Replacing a running binary can break macOS Keychain code-signature verification.");
  }
}
