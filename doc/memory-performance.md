# Memory profiling

Diagnostics are disabled by default. From `src`, run:

```sh
go run ./cmd/chatmark -memstats=5s -heap-profile=/tmp/chatmark-heap.pprof /path/to/workspace
go tool pprof -http=127.0.0.1:8080 /tmp/chatmark-heap.pprof
```

Quit normally to write the heap profile. It forces a final GC and describes retained Go heap objects. Memory statistics are bytes, not process RSS; obtain RSS separately with Activity Monitor. Profiles can contain private conversation data.

Compare the same workspace and actions: open, refresh, search, send a reply in a long chat, attach an image, clone, and enable/remove protection. Record idle heap, peak RSS, latency and GC CPU. Warm filesystem caches consistently. For GC experiments, launch with `GODEBUG=gctrace=1`, then compare default settings with `GOGC=50`. `GOMEMLIMIT` is a soft Go runtime budget, not an RSS cap. No application-wide limit is imposed without measurements.

Run reproducible allocation benchmarks from `src`:

```sh
go test ./internal/workspace ./internal/conversation -run '^$' -bench 'Benchmark(ListAll|AppendLongConversation)$' -benchmem -count=3
```

Initial baseline (Apple M4 Pro, Go 1.27.4, one run):

| Operation | Time/op | Bytes allocated/op | Allocations/op |
| --- | ---: | ---: | ---: |
| List 24 chats, 16,384 text lines each | 26.44 ms | 23,262,657 | 4,530 |
| Append a short reply to 128 long messages | 2.03 ms | 5,346,952 | 2,263 |

These are synthetic allocation measurements, not live-workspace RSS or peak memory measurements.

## Implemented memory bounds

- Sidebar listings contain metadata only, including archived chats. Full-text search starts after a 120 ms debounce on a background worker; a superseded query is cancelled. Only active message content is indexed. System prompts, reasoning, compacted originals and encrypted bodies remain excluded.
- Search parses one file at a time using the existing format parser. Its LRU holds at most 8 MiB of normalized text and 256 entries. Larger chats are searched without being cached. File identity, size and modification time invalidate changed entries; refresh and application saves explicitly clear cached text. A full file is still temporarily loaded during search.
- Single-chat edits, metadata changes and protection changes update the affected sidebar entry. Bulk folder/tag operations and explicit refresh still rescan metadata. Task-lock rescans are preserved for correctness.
- Append parses only new frames and relocates old content slices into one new raw document. Atomic file replacement and streaming SHA-256 revision checks preserve stale-write protection. A complete new raw string and file write are still required; this is not an append-only disk format.
- Provider HTTP requests use a replayable pipe and bounded JSON string chunks. Base64 data URLs share their existing image string instead of duplicating it. Retry creates a fresh body, and closing the body releases blocked writers. Request trees and base64 image strings remain in memory. HTTP requests now use streaming transfer without a precomputed Content-Length.
- Outbound static images are limited to a 4,096-pixel side and 16 megapixels. Decoding is rejected above 40 megapixels; decoding/resampling still requires temporary pixel buffers. PNG/WebP output is lossless PNG, JPEG uses quality 90 and preserves EXIF orientation, and animated GIFs pass through. Workspace originals are unchanged.
- Import, export, clone and protection conversion load one copied attachment at a time. Authentication happens before decryption conversion writes, with rollback and interrupted-conversion recovery retained. The existing per-file and 128 MiB aggregate limits still apply.
- Undo retains one change per chat, up to 16 recently changed chats and an estimated shared 8 MiB payload. An oversized change has no retained undo. Switching chats does not immediately discard undo. Completed generations continue to be cleaned up; unsaved replies remain recoverable.
- Python's default linear-memory ceiling is 128 MiB, configurable before startup with `CHATMARK_PYTHON_MEMORY_MIB=64..256`. This is a ceiling, not a reservation. The compiled runtime and embedded archive stay shared; local WASM input bytes become collectable after compilation without an explicit assignment to nil.
- Draft attachments keep their existing bounded snapshot behavior so changing/deleting an original file cannot change a pending message. No unconditional GC percentage or memory limit is imposed by the application.

## Verification results

Same machine and Go version as the initial baseline; representative values from three final runs unless noted:

| Operation | Before bytes/op | After bytes/op | Before time/op | After time/op |
| --- | ---: | ---: | ---: | ---: |
| List all synthetic chats | 23,262,657 | ~488,000 | 26.44 ms | ~0.64 ms |
| Append a short reply | 5,346,952 | ~2,627,000 | 2.03 ms | ~1.04 ms |
| Serialize/send 4 MiB ASCII payload to a discard reader | ~4,209,000 buffered | ~33,327 streamed | ~1.78 ms | ~2.85 ms |

The request benchmark isolates serialization and a local pipe, not network latency. Streaming trades some CPU for bounded scratch space. It excludes the already allocated input and does not measure total request peak RSS. Revision validation of a ~1.4 MiB file allocates ~34 KiB per check (one run).

Validation includes the full Go test suite and race detection for workspace, conversation, provider and desktop. Regression coverage includes search privacy/cancellation/cache eviction, frame offsets after repeated append, stale writes, replaying HTTP retries, image dimensions/alpha/orientation, per-file asset cleanup, corrupt encrypted assets, undo eviction and Python allocation failure/recovery. Live-workspace peak RSS remains to be measured with the opt-in diagnostics above.

With `GOGC=50`, three additional runs measured ~0.61 ms for listing and ~1.02 ms for append, with essentially unchanged bytes allocated per operation. This does not establish an RSS or GC CPU benefit on a real workspace, so the default GC setting remains unchanged and deployment-specific tuning stays available through Go's environment variables.
