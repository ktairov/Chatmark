# Python WASI startup and bundle measurements

> Historical notes from the Tauri era. For the current Go app, see the [README](../README.md) and [architecture](architecture.md).

Measured on 2026-10-09 on an Apple M4 Pro, arm64, with the release profile and the resources packaged in Chatmark 0.1.184. These measurements cover the embedded runtime rather than model latency, Tauri IPC, or application startup.

## Reproduce

From `src/`:

```sh
node scripts/prepare-python-wasi.mjs
node scripts/benchmark-python-wasi.mjs
```

The benchmark creates a temporary, initially empty Wasmtime cache and runs one ignored Rust benchmark in two separate processes. The first process compiles `python.wasm`; the second reuses that cache. Both instantiate Python five times using the same Engine/Module in their own process. Every invocation imports `json` and `math`, computes a value, and captures stdout. Cargo compilation is outside the reported durations. The script removes its temporary cache after completion.

## Startup

| Scenario | Engine/module preparation | Five Python invocations, milliseconds |
| --- | ---: | --- |
| Empty Wasmtime cache | 427.53 ms | 92.10, 85.48, 86.23, 85.39, 86.43 |
| New process with populated cache | 87.24 ms | 92.91, 90.69, 89.04, 89.08, 89.23 |

This is one paired measurement, not a percentile or a cross-machine guarantee. The OS file cache can affect both results. The first process has no pre-existing Wasmtime cache, but its resource files may already be in the OS cache.

The current runtime compiles once per application process through `OnceLock`, and Wasmtime caches compilation between processes. Repeated calls still initialize a new Python instance, costing about 85–93 ms in this workload. Preparation occurs before the 10-second guest execution deadline. These measurements do not justify replacing the runtime or adding precompiled, platform-specific machine code. Such a change should follow a concrete dependency or execution requirement and measurements on the supported machines.

## Package size

The macOS bundle was measured using `du -sk`, so these are allocated disk sizes. Individual files below use their byte lengths; download size and filesystem compression can differ.

| Component | Size |
| --- | ---: |
| Chatmark.app 0.1.184 | 78.90 MiB allocated |
| Bundled Python resources | 40.10 MiB allocated |
| `python.wasm` | 30,522,756 bytes, 29.11 MiB |
| Native Chatmark executable | 39,291,776 bytes, 37.47 MiB |
| Vendored compressed Python archive | 14,291,017 bytes, 13.63 MiB |

The vendored ZIP is a build input; the application bundles its extracted runtime, not an additional copy of that ZIP. Wasmtime's compilation cache is stored outside the bundle in the application cache directory. It is not part of these bundle sizes.

## Current execution boundaries

The guest has read-only access to its bundled standard library. It has no workspace mount, network access, package installation, or state shared across calls. Limits are 8,000 code bytes, 12,000 bytes per stdout/stderr pipe, 256 MiB guest memory, and 10 seconds of execution. Stop interrupts execution through Wasmtime epoch interruption. Preparation of a cold runtime is not included in that execution limit.
