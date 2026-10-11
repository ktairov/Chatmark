# Scheduled tasks

## Interface

- Open an unencrypted, unarchived conversation, select its model, then choose **Schedule task…** from the conversation menu.
- Enter a name and repeatable prompt, choose daily or weekly execution and a local time. **Execution** edits this task's model, model-specific Thinking modes, skills, and unified Tools switch independently of its conversation. Model names use the shared catalog with IDs only as a fallback. Saving waits for capability lookup and requires a supported Thinking choice and available skills. Without a Brave key, a warning explains that web search is unavailable; other tools still work. Saving an enabled task registers a macOS user LaunchAgent.
- **Tasks** sits beside **Archive** in the sidebar. It is a flat list, without folders. Selecting a task opens its own details screen: instruction, schedule, next run, run history, and the selected run's saved response. Multiple tasks may target the same conversation without sharing selection or run history. Use **Destination** to open that conversation explicitly.
- Task actions: **Run now**, **Schedule…**, **Pause / Resume**, **Delete task…**. Deleting a task moves its definition and journals to Trash, removes its calendar registration, and keeps the conversation.
- The list shows the next run, running state, paused/uninstalled state, and the latest failure. Completion refreshes the conversation unless there are unsaved title/system-prompt edits or an active message edit/generation.

## Execution

The scheduled process calls the same provider, streaming, checkpoint, skill, and tool pipeline as interactive generation, without creating a Tauri window. It appends a user request and assistant response to the existing Markdown conversation; partial responses and errors are preserved. The user message's author records the task name, and message IDs identify the task/run.

Provider, model, Thinking, selected skills, and Tools are copied at creation and independently editable in the task. Each run starts with the task instruction and the destination's system prompt (when enabled), not accumulated conversation history. Add explicit conversation/message references with `@` in **Run context**; these use the shared 60,000-character reference budget. Encrypted references are rejected. **Include the last successful result** adds up to 6,000 characters from this task's most recent available successful response, never another task's result or a failed partial. The checkbox can disable this carry-over. Existing task definitions use the same clean-context defaults without rewriting conversations. Reports continue to be appended to the destination.

Provider credentials remain in local application settings, never in task definitions or launch arguments. External providers receive the selected task context. No passwords are persisted: encrypted and archived conversations cannot run scheduled tasks.

Each execution has a ten-minute limit. A run first enters **Queued**, waiting up to 30 minutes for its conversation or a workspace-wide mutation. Waiting never contacts the provider. After acquiring its conversation lock, it reloads the latest saved chat and executes once. Other conversations and new chats remain usable. Workspace-wide mutations require an exclusive workspace lock. One scheduled calendar slot runs at most once; failed or interrupted runs are not automatically retried and billed again. **Run now** creates an explicit new attempt. OS locks release if the process dies; orphaned running/queued journals are shown as interrupted on refresh. Saved partial messages remain intact.

## Result modes

**Report** appends every successful report. **Monitoring** produces an initial baseline, then asks the model to compare checked findings with the last successful report. An exact `CHATMARK_NO_CHANGE` response with an available baseline records an `unchanged` run without rewriting the destination or adding messages. Other responses are reports. No-change decisions are model judgments, not a guaranteed semantic diff; write the task instruction to define what counts as a significant change. No-change without a baseline is rejected. Monitoring holds streamed output until its outcome is known.

## Storage layout

```text
.chatmark/tasks/
  .workspace.lock
  <task-uuid>/
    task.json
    .run.lock
    runs/<run-id>.json
```

All task data lives here; there is no separate `task-runs` folder. Definitions contain no secrets. Journals record status, timestamps, and errors, not duplicate conversation content. The native LaunchAgent plist belongs in `~/Library/LaunchAgents/`, outside the workspace, because macOS requires this location.

Conversation operations hold a shared workspace lock and an exclusive per-conversation lock under `.chatmark/tasks/.chat-locks/`. Folder moves/deletions and workspace-wide tag changes require the exclusive workspace lock. Reads remain available. Saving a stale UI conversation snapshot is rejected using its stored modification timestamp. Editors outside Chatmark do not honor these advisory locks; avoid editing the same conversation externally during a run.

## CLI / cron

```sh
"/Applications/Chatmark.app/Contents/MacOS/chatmark" run-task \
  --workspace "/path/to/workspace" --task "<task-uuid>"
```

Optional flags: `--scheduled` (calendar-slot deduplication and enabled check), `--config PATH`, `--resources PATH` (bundled Python WASI folder), `--cache PATH`. `--help` documents the command. CLI output is a JSON run status; failures return a nonzero exit code. No GUI is opened. Cron can call this executable too; the application currently manages calendars through macOS `launchd`, not crontabs.

The schedule uses the Mac's local timezone. A sleeping Mac may execute one coalesced missed calendar trigger after waking. A powered-off Mac cannot execute tasks; the user must be logged into their GUI session. Ambiguous calendar times use their first occurrence; nonexistent daylight-saving times are skipped. Registered jobs refer to an explicit app executable path: after moving/replacing the app or moving a workspace, re-save or resume the schedule. Workspace copies do not automatically install their tasks on another machine.

## Verification

Tests use temporary workspaces and a local mock provider. They check message persistence, calendar-slot deduplication, stale-save rejection, locks, archive protection, plist escaping, and task controls without registering real LaunchAgents or accessing real providers.
