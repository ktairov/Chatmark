# Streaming UI measurements

> Historical notes from the Tauri era. For the current Go app, see the [README](../README.md) and [architecture](architecture.md).

Measured on 2026-10-09 on an Apple M4 Pro with React's development Profiler in Vitest/jsdom. The workload opens a conversation with 60 completed Markdown messages, starts a reply, and delivers 25 content chunks in separate updates. Counters are cleared after mounting and starting generation; only those 25 updates are measured.

## Reproduce

From `src/`:

```sh
npm run test:profile
```

The test prints `STREAM_PROFILE` with the actual React render duration, commit count, and number of calls to `react-markdown` for completed messages. Instrumentation is enabled only for this command. The profile also verifies that the live answer remains visible and that completed messages are not reparsed.

| Version | Completed Markdown renders | React commits | Sum of actual render durations |
| --- | ---: | ---: | ---: |
| Before Markdown memoization | 1,500 | 25 | 355.35 ms |
| After Markdown memoization and a stable link-error callback | 0 | 25 | 140.55 ms |

These are individual local measurements, not production percentiles. jsdom does not measure layout, paint, GPU work, or WebView behavior. The render count is the main reproducible result: each chunk previously reparsed all 60 completed messages. With `React.memo`, unchanged text and the same callback skip that work, while the live response and edited messages still update. Changing a link-error callback invalidates the memoized result so handlers are not stale.

The remaining card wrappers and App coordination still render per chunk. The operation registry and chunk timing have not been throttled. The measured parsing overhead was addressed first; additional batching, memoization, or virtualization should follow a browser/WebView profile showing a remaining bottleneck.
