import { createHash } from "node:crypto";
import { access, mkdir, mkdtemp, readFile, rm, copyFile, writeFile } from "node:fs/promises";
import { spawnSync } from "node:child_process";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

if (process.platform !== "darwin") process.exit(0);
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const source = path.join(root, "branding/AppIcon.icon");
const output = path.join(root, "src-tauri/resources/app-icon");
const marker = path.join(output, "fingerprint");
const toolchain = spawnSync("xcodebuild", ["-version"], { encoding: "utf8" });
if (toolchain.status !== 0) throw new Error("Xcode with Icon Composer support is required to build the macOS icon.");
const hash = createHash("sha256").update(toolchain.stdout);
for (const file of ["icon.json", "Assets/Artwork.png"]) hash.update(await readFile(path.join(source, file)));
hash.update(await readFile(fileURLToPath(import.meta.url)));
const fingerprint = hash.digest("hex");
const current = await readFile(marker, "utf8").catch(() => "");
const complete = await Promise.all(["Assets.car", "AppIcon.icns"].map(file => access(path.join(output, file)))).then(() => true, () => false);
if (current === fingerprint && complete) process.exit(0);
await mkdir(output, { recursive: true });
const temporary = await mkdtemp(path.join(tmpdir(), "chatmark-app-icon-"));
try {
  const result = spawnSync("xcrun", ["actool", "--compile", temporary, "--app-icon", "AppIcon",
    "--minimum-deployment-target", "10.13", "--platform", "macosx", "--target-device", "mac",
    "--output-partial-info-plist", path.join(temporary, "partial.plist"), source], { encoding: "utf8" });
  if (result.status !== 0) throw new Error(`Cannot compile the macOS app icon:\n${result.stderr || result.stdout}`);
  for (const file of ["Assets.car", "AppIcon.icns"]) await copyFile(path.join(temporary, file), path.join(output, file));
  await writeFile(marker, fingerprint);
  console.log("Compiled the native macOS app icon.");
} finally {
  await rm(temporary, { recursive: true, force: true });
}
