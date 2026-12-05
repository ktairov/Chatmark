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
