import { createHash } from "node:crypto";
import { spawn } from "node:child_process";
import { mkdir, readFile, stat, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import path from "node:path";

const projectRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const archive = path.join(projectRoot, "src-tauri", "vendor", "python-wasi-3.14.7.zip");
const destination = path.join(projectRoot, "src-tauri", "resources", "python-wasi");
const marker = path.join(destination, ".verified-sha256");
const expectedHash = "2e064d3fb8172471d39d741348efa722349c40b96301f69968dff714999c584b";

const hash = createHash("sha256").update(await readFile(archive)).digest("hex");
if (hash !== expectedHash) throw new Error("Bundled Python WASI archive failed its SHA-256 check.");

let ready = false;
try {
  ready = (await readFile(marker, "utf8")).trim() === expectedHash
    && (await stat(path.join(destination, "python.wasm"))).size === 30_522_756
    && (await stat(path.join(destination, "lib", "python3.14", "os.py"))).isFile();
} catch { /* The runtime has not been extracted yet. */ }

if (!ready) {
  await mkdir(destination, { recursive: true });
  await new Promise((resolve, reject) => {
    const child = spawn("unzip", ["-oq", archive, "-d", destination], { stdio: "inherit" });
    child.once("error", reject);
    child.once("exit", code => code === 0 ? resolve() : reject(new Error(`unzip exited with code ${code}.`)));
  });
  await writeFile(marker, `${expectedHash}\n`, "utf8");
  console.log("Prepared bundled Python WASI runtime.");
}
