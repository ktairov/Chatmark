import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const projectRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const cache = await mkdtemp(path.join(tmpdir(), "chatmark-python-benchmark-"));
try {
  for (const scenario of ["cold_cache", "cached_restart"]) {
    const result = spawnSync("cargo", ["test", "--release", "--features", "runtime-benchmarks", "--lib", "python_tool::benchmarks::benchmark_runtime_startup", "--", "--ignored", "--nocapture"], {
      cwd: path.join(projectRoot, "src-tauri"),
      env: { ...process.env, CHATMARK_PYTHON_BENCH_CACHE: cache },
      encoding: "utf8",
      maxBuffer: 5_000_000,
      timeout: 600_000,
    });
    if (result.error || result.status !== 0) throw new Error(result.error?.message || result.stderr || result.stdout);
    const match = result.stdout.match(/^PYTHON_BENCHMARK (.+)$/m);
    if (!match) throw new Error("Python benchmark did not return measurements.");
    console.log(JSON.stringify({ scenario, ...JSON.parse(match[1]) }));
  }
} finally {
  await rm(cache, { recursive: true, force: true });
}
