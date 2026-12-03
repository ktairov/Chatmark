# Cross-platform builds and GitHub Releases

> Historical notes from the Tauri era. For the current Go app, see the [README](../README.md) and [architecture](architecture.md).

Recorded: 2026-10-31.

Status: planning only; implementation is deferred until a separate request. No repository creation, publication, workflow setup or platform port is authorized by this document alone.

## Direction

Use native GitHub-hosted runners to build and test Windows, Linux and macOS packages. Local Windows/Linux virtual machines are not required for the normal development workflow. Begin with the current Tauri 2 application; reuse the pipeline for a later Tauri 3/CEF experiment.

Standard GitHub-hosted runners are free for public repositories. Artifact and cache storage have separate allowances; do not assume all storage or larger runners are free. See [GitHub Actions billing](https://docs.github.com/en/billing/concepts/product-billing/github-actions).

## 1. Prepare the public repository

- Select a public GitHub repository and the project license.
- Add GitHub as an additional remote, preserving the existing local backup remote.
- Review the source and release contents before publication; application credentials, personal workspaces and local configuration do not belong in the repository or packages.
- Preserve dependency notices, including the bundled CPython WASI license and archive checksum verification.

## 2. Make the build entry point portable

- Replace the macOS-only `--bundles app` assumption in `src/scripts/build-app.mjs` with platform-specific package targets/configuration.
- Use one version derived from the release tag for every platform. Matrix jobs must not independently increment or commit `build-number.json`; local development numbering can remain separate.
- Replace the external `unzip` dependency in Python runtime preparation with cross-platform extraction.
- Resolve configuration, cache and resource directories consistently for GUI and headless CLI, using each platform's application directories instead of hard-coded macOS paths.
- Keep macOS icon tooling and ServiceManagement code limited to macOS builds.

## 3. Establish the build matrix

| Platform | Architecture | Initial packages |
| --- | --- | --- |
| macOS | ARM64 | `.app.zip`, `.dmg` |
| macOS | x64 / Intel | `.app.zip`, `.dmg` |
| Windows | x64 | NSIS `.exe` |
| Linux | x64 | `.deb`, AppImage |

Use [Tauri Action](https://v2.tauri.app/distribute/pipelines/github/) on native runners. Pin suitable runner images and toolchains, use the committed npm/Cargo lockfiles, and cache dependencies by OS, architecture and lockfile. Give artifacts unambiguous version/platform/architecture names.

Start with two workflows:

- **CI:** pull requests and pushes run TypeScript/frontend checks and applicable Rust tests/checks.
- **Build / Release:** manual dispatch creates downloadable Actions artifacts; a version tag such as `v0.2.0` creates release packages.

First milestone: manually dispatch the matrix and obtain green builds with Actions artifacts. Connect tag-driven publication only after this baseline works.

## 4. Resolve platform gaps using CI results

- Verify filesystem operations, permissions, path handling, encryption and packaged resources on Windows/Linux.
- Adapt Unix-only test harnesses where equivalent behavior needs Windows coverage.
- Verify menus, configurable shortcuts, window closing/reopening and application lifecycle behavior.
- Keep shared task definitions, queueing, slot deduplication and headless execution. Implement one shared OS registration per user: existing SMAppService on macOS, Task Scheduler on Windows, and a systemd user timer on Linux.
- Until an OS scheduler adapter is implemented and verified, expose its unsupported status rather than reporting successful registration.

## 5. Test the produced packages

A successful compile alone does not establish desktop compatibility. Add package/install and native smoke checks in Actions:

- Launch the packaged application and create a temporary workspace.
- Save and reload a conversation; exercise encryption and attachment paths.
- Execute the bundled Python runtime and read its resources from the installed package.
- Run the headless CLI against temporary workspaces and a local mock provider.
- Add a small native UI smoke suite for Windows/Linux; use a virtual display where needed on Linux.
- Check scheduler registration/execution on supported OS configurations separately from the headless runner tests.

Keep paid inference and account authorization checks separate from normal CI tests. CI mocks must not be reported as proof of real provider access.

## 6. Publish tagged releases

Each build job uploads its packages as Actions artifacts. A final publishing job waits for the entire required matrix to succeed, then publishes one GitHub Release containing the installers, SHA-256 checksums and release notes. Early cross-platform validation releases are prereleases.

Set up macOS signing/notarization and determine the Windows signing method. Release signing belongs in the release workflow with appropriate secrets; PR checks do not need signing credentials. Local manual re-signing is not the release process.

## Implementation sequence

1. Portable build script and platform configuration.
2. Manually dispatched matrix with downloadable artifacts; fix compilation/package failures.
3. Platform behavior and scheduler adapters, with native smoke checks.
4. Tag-driven Releases and distribution signing.

Verify and commit each implementation package separately. This sequence is recorded for later work, not an instruction to start it now.

## Separate later work: Tauri 3 and bundled Chromium

The first cross-platform pipeline targets Tauri 2. Official CEF support currently belongs to Tauri 3 alpha. A future experiment should first validate the Tauri 3 migration, then CEF, plugin compatibility, browser profile/localStorage handling, subprocess dispatch and headless tasks without starting Chromium. See [Tauri 3 migration](https://v3.tauri.app/start/migrate/from-tauri-2/) and [CEF runtime](https://v3.tauri.app/develop/cef/). This migration is not part of the initial cross-platform build work.
