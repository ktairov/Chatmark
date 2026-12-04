# Chatmark architecture

Chatmark is a Go application with a native MyGo interface. The entry point in
`src/cmd/chatmark` opens the desktop application or runs a headless scheduled-task
command.

| Package | Responsibility |
| --- | --- |
| `internal/desktop` | Native views, navigation, settings, and conversation state. Workers perform I/O and dispatch results to the UI thread. |
| `internal/conversation` | Markdown framing, metadata, edits, encryption, and scheduled-task records. |
| `internal/workspace` | Workspace indexing, attachment storage, revision checks, and file operations. |
| `internal/provider` | Model discovery, protocol adapters, response streaming, and tool rounds. |
| `internal/chatgptauth` | ChatGPT account sign-in and session storage. |
| `internal/localtools` | Workspace tools, skill packages, memory, web access, and Python in WASI. |
| `internal/tasks` | Schedules, run history, locking, dispatch, and macOS registration. |
| `internal/settings` | Settings and native navigation state. |
| `internal/chatmarkdown`, `internal/mathrender` | Markdown normalization and math rendering. |

The workspace stores each conversation in Markdown. Chatmark preserves
conversation IDs, compatible metadata, and the original attachments when opening
existing workspaces. Active drafts and streaming responses live in memory.
Writes use revision checks and atomic file replacement. Credentials and navigation
state are separate from workspace files.

A scheduled task uses the same provider and tool packages as a chat. On macOS,
the registered LaunchAgent invokes `scheduler-tick`, which dispatches due tasks
to separate headless workers. The bundled scheduler is used with a team-signed
app. Local ad hoc builds use a per-user LaunchAgent.

`src/runtimeassets.go` embeds the Python WASI archive and keybinding registry.
`src/tools/buildapp` builds the macOS bundle and reserves the next patch version.
See the [README](../README.md) for build commands and [testing](testing.md) for
verification.

## Related documentation

- [Workspace storage and encryption](storage.md)
- [Provider setup](user-guide.md#choose-a-provider) and [ChatGPT Plan sessions](chatgpt-provider.md)
- [Workspace tools](built-in-tools.md) and [skill packages](skills.md)
- [Scheduled tasks and the headless CLI](scheduled-tasks.md)
