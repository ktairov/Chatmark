# Test suites

Run commands from `src/`. Default tests are deterministic and do not use a real
provider, account, or public website. HTTP protocol tests use a bounded local
server from `src-tauri/src/test_support.rs`.

`npm run tauri:build:app` does not require quitting Chatmark first. It builds into
the existing output directory without stopping or restarting the application.
Relaunch Chatmark manually after a successful build to use the new version.

## Fast regression tests

```sh
npm test
npx tsc --noEmit
cargo test --lib --manifest-path src-tauri/Cargo.toml
cargo clippy --manifest-path src-tauri/Cargo.toml --all-targets -- -D warnings
```

Strict Clippy passes without command-line lint exclusions. Two command-local
`expect(too_many_arguments)` annotations preserve Tauri's existing IPC arguments
and separately injected state; internal operations use typed parameter groups.

App integration tests are grouped into navigation, menus, composer, sidebar,
providers, encryption, generation, and Compact. They share `src/test/appHarness.tsx`.
Import that harness before App or API modules so its native-boundary mocks take
effect before those modules load. Use `recreateRoot()` when simulating a restart.

Keep detailed keyboard/filtering matrices in component tests. App tests should
cover wiring, persisted state, asynchronous races, and complete user workflows.
Do not repeat every component case through App.

## Browser layout regressions

```sh
npx playwright install chromium webkit
npm run test:layout
npx tsc --noEmit -p browser/tsconfig.json
```

Eight scenarios run at compact and wide viewports: language selection/Russian settings layout, article card layout/Markdown export, composer send/newline keys, keybinding control alignment/recording, composer alignment, generation
footer alignment, task icons/schedule controls, and account controls/catalog
refresh stability. Shortcut recording also runs in WebKit, using a mouse click
and page-level keyboard input to catch missing focus and conflicting shortcuts.
Fixtures render production React components and CSS while
stubbing only native operations. They do not sign in or contact providers.

Measure element bounds for layout regressions instead of asserting CSS source
strings. These browser checks complement, rather than replace, desktop WebView
checks. Browser fixtures are not included in the production Vite build.

## Streaming profile

```sh
npm run test:profile
npx tsc --noEmit -p profiles/tsconfig.json
```

This explicitly runs the sixty-message/twenty-five-chunk React profile, outside
the normal test suite. It prints render measurements and verifies that completed
Markdown is not reparsed. Durations are diagnostic, not timing pass/fail thresholds.

## Optional live smoke tests

```sh
cargo test --manifest-path src-tauri/Cargo.toml --lib --features live-tests live_tests -- --ignored --nocapture
```

These tests are separately located in `src-tauri/src/live_tests/`. They access
public PDF/HTML pages and a local Ollama model; availability and model output are
not deterministic. `CHATMARK_SMOKE_OLLAMA_URL` overrides the Ollama base URL
(default `http://127.0.0.1:11434/v1`); `CHATMARK_SMOKE_MODEL` overrides the model
(default `gpt-oss:20b`). No real workspace is used.

To compile and list optional tests without making requests:

```sh
cargo test --manifest-path src-tauri/Cargo.toml --lib --features live-tests,runtime-benchmarks -- --list
```

## Python startup benchmark

```sh
node scripts/prepare-python-wasi.mjs
node scripts/benchmark-python-wasi.mjs
```

The script enables `runtime-benchmarks` and runs the separate ignored benchmark
in `src-tauri/src/benchmarks/python.rs`, using a disposable cache. It measures
cold compilation and cached restart, not LLM latency.

## Stable macOS build signatures

`npm run tauri:build:app` selects an available Developer ID Application, Apple
Development, or Apple Distribution certificate (in that order) and supplies it
through the temporary Tauri config. When a category has several certificates,
set `APPLE_SIGNING_IDENTITY` to the exact certificate name or SHA-1 fingerprint.
No developer-specific identity is committed. Missing, ambiguous, or ad-hoc
identities fail before the build counter changes. `tauri dev` remains available
without a certificate.

After packaging, the script runs strict deep signature verification and checks
the bundle identifier and team identity. Verification failure fails the build
and rolls back the counter. No manual re-signing step is needed. This is local
signing, not notarization; public distribution is a separate release workflow.
Start the new app normally to reconcile the bundled scheduler registration.

Verify the signing selection checks with `npm test -- scripts/build-signing.test.mjs`.
