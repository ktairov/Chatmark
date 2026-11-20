# Scheduled tasks

## Interface

- Open an unencrypted, unarchived conversation, select its model, then choose **Schedule task…** from the conversation menu.
- Enter a name and repeatable prompt, choose daily/weekly execution at a local time, or **Every N minutes** (whole minutes, minimum 1, maximum 525600). **Execution** edits this task's model, model-specific Thinking modes, skills, and unified Tools switch independently of its conversation. Model names use the shared catalog with IDs only as a fallback. Saving waits for capability lookup and requires a supported Thinking choice and available skills. Without a Brave key, a warning explains that web search is unavailable; other tools still work. Enabled tasks share one macOS user LaunchAgent, `com.chatmark.scheduler`.
- **Tasks** sits beside **Archive** in the sidebar. It is a flat list, without folders. Selecting a task opens its own details screen: instruction, schedule, next run, run history, and the selected run's saved response. Multiple tasks may target the same conversation without sharing selection or run history. Use **Destination** to open that conversation explicitly.
- Task actions: **Run now**, **Schedule…**, **Pause / Resume**, **Delete task…**. Deleting a task preserves pending run records in Markdown, directly removes disposable runtime/progress/stop files without Finder or Trash, then removes its definition and updates the shared scheduler. The lock file remains to preserve synchronization. Conversation reports and historical run records are kept; cleanup failures leave the task definition intact.
- The list shows the next run, running state, paused/uninstalled state, and the latest failure. Completion refreshes the conversation unless there are unsaved title/system-prompt edits or an active message edit/generation.

## Execution

The scheduled process calls the same provider, streaming, checkpoint, skill, and tool pipeline as interactive generation, without creating a Tauri window. It appends a user request and assistant response to the existing Markdown conversation; partial responses and errors are preserved. The user message's author records the task name, and message IDs identify the task/run.

Assistant text and reasoning remain in memory until completion, Stop or error; the Markdown conversation is not rewritten for each chunk. A normal terminal save preserves partial output. An abrupt process exit can lose the unsaved answer. Task runtime/progress journals still update independently for the task screen and run recovery; they are not per-chunk conversation checkpoints.

Provider, model, Thinking, selected skills, and Tools are copied at creation and independently editable in the task. Each run starts with the task instruction and the destination's system prompt (when enabled). **Include original discussion** adds up to 32,000 content characters from active source messages selected at creation, as reference data; their IDs are stored, so later edits are reflected but later messages and task reports are excluded. Truncation is explicitly marked. Turn the checkbox off for a standalone instruction. Existing definitions without a selection use original non-task messages dated at or before task creation; saving them fixes that selection without a migration. Encrypted conversations cannot be scheduled.

Add explicit conversation/message references with `@` in **Run context**; these use the shared 60,000-character reference budget. Encrypted references are rejected. **Include the last successful result** adds up to 6,000 characters from this task's most recent available successful response, never another task's result or a failed partial. The checkbox can disable this carry-over. Original discussion is not a monitoring baseline: a first monitoring run still needs an initial report. Reports continue to be appended to the destination.

Automatic original-discussion context uses the same visibility rules as normal chat: local notes, excluded/inactive messages and disabled summaries are omitted. These rules are checked at execution time even for IDs saved by an older version.

Provider credentials remain in local application settings, never in task definitions or launch arguments. External providers receive the selected task context. No passwords are persisted: encrypted and archived conversations cannot run scheduled tasks.

Interactive and scheduled generations share automatic stream recovery. Each provider turn allows two retries for connection/timeout/body failures, premature EOF, or HTTP 429/502/503/504, with 2s/5s backoff and small jitter. Numeric and HTTP-date `Retry-After` are honored; advice over five minutes ends the attempt rather than retrying early. Partial text is retained in the same message and sent as assistant context with a continuation instruction. This is a new, potentially billable request, not a protocol-level stream resume, so wording or seams may differ. Completed tool results remain in the request; tools themselves are not retried, and identical completed write/delete/Python actions requested again during recovery are rejected. Incomplete tool calls are discarded. Stop cancels backoff and network waiting. Authentication, invalid requests/models, context limits and tool execution failures do not trigger stream retries. Recovery stays inside the original task run and its existing timeout.

Repeated leaked tool-call markup uses the same bounded format recovery as interactive chats: up to two corrections separated by actual tool progress, then one attempt to finish from collected results with tools disabled. This keeps successful searches/reads without restarting the task. Invalid final output still records a failed run. Earlier failed runs are not modified or replayed automatically.

Each execution has a ten-minute limit. A run first enters **Queued**, waiting up to 30 minutes for its conversation or a workspace-wide mutation. Waiting never contacts the provider. After acquiring its conversation lock, it reloads the latest saved chat and executes once. Other conversations and new chats remain usable. Workspace-wide mutations require an exclusive workspace lock. One scheduled calendar slot runs at most once; failed or interrupted runs are not automatically retried and billed again. **Run now** creates an explicit new attempt. OS locks release if the process dies; orphaned running/queued journals are shown as interrupted on refresh. Saved partial messages remain intact.

## Result modes

**Report** appends every successful report. **Monitoring** produces an initial baseline, then asks the model to compare checked findings with the last successful report. An exact `CHATMARK_NO_CHANGE` response with an available baseline records an `unchanged` run in a hidden service comment without adding messages. Other responses are reports. No-change decisions are model judgments, not a guaranteed semantic diff; write the task instruction to define what counts as a significant change. No-change without a baseline is rejected. Monitoring holds streamed output until its outcome is known.

## Progress and notifications

The task screen polls a run-scoped progress snapshot every second: streamed text, tool arguments/status/short results, duration and **Stop**. The runner records the first token immediately, coalesces text snapshots to 250 ms, records tool transitions immediately, and flushes the final snapshot. Stop signals one exact queued/running run without killing the app; waiting can be cancelled before a provider request, and running cancellation preserves saved partial output. Stopped runs have their own status rather than an error notification. Unexpected process death is journaled as failed on refresh; there is no automatic paid retry.

New reports and failures get a persistent unread marker and an in-app notification while Chatmark is open. Opening the task marks its latest relevant result as read. Unchanged monitoring runs neither notify nor clear an earlier unread report. Native OS notifications while the app is closed are not implemented. The registration flag checks `SMAppService` for bundled services and `launchctl print` for legacy agents. Both paths share a 30-second in-memory cache, invalidated after scheduler registration changes or deletion. External registration changes may take up to 30 seconds to appear.

The task list refreshes every 30 seconds, on focus, and immediately after task changes. Its blocking file reads and system service queries run on a worker thread, keeping the main thread available for navigation and chat loading. Each refresh discovers definitions once and passes each known task to history loading; last-run and unread state share that history instead of independently rescanning the definitions. Conversation bodies still use the existing validated ID-to-path lookup, with scan fallback for stale or cold hints. Task discovery also refreshes a bounded in-memory task-ID-to-owner-path hint map (at most 4,096 entries across workspaces). The per-second progress request validates the hinted path and owner ID, then rereads only that conversation's frontmatter, so external instruction/settings changes are visible immediately. Missing, renamed, replaced or symlinked paths discard the hint and trigger discovery; no task definitions or conversation content are cached. The completed-progress fallback reuses that same resolved task. No persistent task index is added.

## Storage layout

```text
conversation.md
  YAML frontmatter: tasks (definitions, schedule, execution settings, seen_run_id)
  body: <!-- chatmark:task-run { ... } --> (completed run records)
  message metadata: task_id, run_id
.chatmark/tasks/
  .workspace.lock
  .chat-locks/<conversation-id>.lock
  <task-uuid>/
    .run.lock
    runtime/<run-id>.json
    progress/<run-id>.json
    stop.json
```

Task definitions are discovered by scanning conversation frontmatter, not separate JSON files. Run records in the Markdown body contain status, timestamps, errors and tool activity; generated report text remains in messages, without a second full copy in the journal. Failed runs without a saved response may retain partial text in their run record. Definition and history survive removal of completed runtime caches. Ordinary UI saves preserve these service-owned fields even when the UI snapshot predates a task edit.

Only active execution state, progress, stop signals and locks live in `.chatmark/tasks/`. Completed runtime/progress files are removed after the run record is saved in the conversation. If the destination is busy or archived, a terminal runtime record waits for a later refresh with an editable destination before being committed. Do not remove runtime state during execution. Temporary snapshots may contain plaintext generated text, reasoning and tool results. Definitions contain no provider credentials. The native LaunchAgent plist is packaged in `Chatmark.app/Contents/Library/LaunchAgents/`, outside the workspace. Unbundled development runs and older macOS releases retain the legacy user LaunchAgent fallback.

Import pauses all task definitions and does not install schedules. Branching does not copy definitions or run journals. Archiving pauses tasks; restoring does not resume them automatically. Delete task definitions before encrypting a conversation, since frontmatter remains public; retained historical body records are encrypted with the messages. No migration or fallback reader for the former `task.json`, `runs/` or `seen.json` layout is provided.

Conversation operations hold a shared workspace lock and an exclusive per-conversation lock under `.chatmark/tasks/.chat-locks/`. Folder moves/deletions and workspace-wide tag changes require the exclusive workspace lock. Reads remain available. Saving a stale UI conversation snapshot is rejected using its stored modification timestamp. Editors outside Chatmark do not honor these advisory locks; avoid editing the same conversation externally during a run.

## CLI / cron

```sh
"/Applications/Chatmark.app/Contents/MacOS/chatmark" run-task \
  --workspace "/path/to/workspace" --task "<task-uuid>"
```

Optional flags: `--scheduled` (calendar-slot deduplication and enabled check), `--config PATH`, `--resources PATH` (bundled Python WASI folder), `--cache PATH`, and internal `--due-slot UNIX_SECONDS` (the exact selected slot). `--help` documents the command. CLI output is a JSON run status; failures return a nonzero exit code. No GUI is opened. Cron can call this executable too; the application currently manages calendars through macOS `launchd`, not crontabs.

### Shared macOS scheduler

On macOS 13+, the signed application contains `Contents/Library/LaunchAgents/com.chatmark.scheduler.plist`, registered with `SMAppService.agent`. Its `BundleProgram` points to `Contents/MacOS/chatmark` relative to the bundle, and it runs `scheduler-tick` every 60 seconds and once when loaded. The CLI resolves settings/resources/cache using the standard per-user and bundle locations. Each tick reads the saved workspace list from local application settings, scans task definitions in Markdown and starts a separate `run-task --scheduled --due-slot <unix-seconds>` process for each due task. It does not wait for model generation. Detached worker process groups and `AbandonProcessGroup` keep workers alive when the dispatcher exits. A settings-folder lock serializes ticks; per-task and conversation locks protect workers and prevent overlap with manual runs.

```sh
"/Applications/Chatmark.app/Contents/MacOS/chatmark" scheduler-tick
```

For maintenance, `scheduler-sync` reconciles registration without opening a second application window. It uses the same config/resource/cache options and migration rollback as normal startup; use it after installing a rebuilt app if an older running process could not complete migration. It does not reset macOS background-item history for other applications.

Unavailable workspaces are skipped without recreating directories or blocking other workspaces. Forgetting a workspace removes it from future checks. A temporarily unavailable saved workspace keeps the scheduler installed so tasks can resume after reconnection. When all reachable workspaces have no enabled tasks and none are unavailable, the shared job is disabled; enabling a task enables it again without creating another registration. Import remains paused.

Opening an existing workspace or changing the saved workspace list in settings immediately reconciles the shared scheduler. Its existing enabled tasks are discovered from conversation metadata and execute at their saved schedule without opening or saving each task. Already registered inactive workspaces remain included. Paused tasks stay paused, and task definitions, activation boundaries and run history are not rewritten when a workspace is added. Execution uses the locally configured provider connections.

Calendar schedules use the Mac's local timezone. Intervals use epoch-aligned minute buckets. The next-run value is the next schedule boundary; the actual dispatch can lag by the minute polling interval or OS scheduling. Each tick considers only the latest missed slot, so wake/reconnect does not replay a backlog. Newly created, resumed or rescheduled tasks wait for a slot at or after their activation time (`scheduled_after`); instruction/model edits preserve this boundary. A worker receives the exact slot selected by the dispatcher and revalidates it before making a provider request. Finished, failed, stopped and orphaned slots are not automatically billed again; use **Run now** for an explicit retry.

A sleeping or powered-off Mac cannot run tasks. The user must be logged into their GUI session. On macOS, automatic dispatch waits for full wake (CPU and graphics capabilities) and a reachable default network route. Short maintenance/DarkWake windows and unknown power/network states defer execution without creating a run, recording an error, or consuming the schedule slot. The worker rechecks readiness before execution to cover changes after dispatch. Once awake and connected, the next minute tick considers the latest due slot, without replaying a backlog. The check does not wake the Mac, turn on its display, or guarantee provider availability; explicit **Run now** remains available without this automatic-dispatch gate. Sleep or loss of connectivity after a run starts can still interrupt it. Ambiguous calendar times use their first occurrence; nonexistent daylight-saving times are skipped. Minute-by-minute tasks can incur substantial provider/search charges.

On application startup and schedule changes, Chatmark reconciles the one shared registration. Unchanged enabled services are not re-registered on task edits. An executable revision marker in local settings triggers re-registration after a rebuild, following Apple's update guidance. On first use, the legacy shared user LaunchAgent is unloaded and removed before registering the bundled service; registration failure restores the previous legacy descriptor. On the first reconciliation, obsolete `com.chatmark.task.<workspace-hash>.<task-uuid>` agents are unloaded and removed. Task definitions and run history stay intact. After moving the application, launch it once to update the registered executable path. Copies on another machine do not automatically install schedules until opened in Chatmark.

Bundled services are associated with their containing app by macOS. Local builds explicitly sign the whole application bundle with the stable `com.chatmark.desktop` identifier, binding its Info.plist and icon resources rather than relying on the linker's changing executable identifier. The legacy fallback retains `AssociatedBundleIdentifiers` and Launch Services registration. macOS controls the final name/icon and may retain historical entries or require background permission in Login Items. No system background-item database is reset. See [Apple's service migration guidance](https://developer.apple.com/documentation/servicemanagement/updating-helper-executables-from-earlier-versions-of-macos).

## Verification

Tests use temporary workspaces and a local mock provider. They check message persistence, calendar-slot deduplication, unavailable-workspace isolation, activation boundaries, safe legacy-agent cleanup, unchanged shared registration, stale-save rejection, locks, archive protection, plist escaping, and task controls without registering real LaunchAgents or accessing real providers.

Concurrency coverage includes four simultaneous streaming tasks in separate conversations under the same folder and workspace scanning during parallel atomic writes. Scans use directory-entry types without stat'ing unrelated temporary paths and tolerate entries that disappeared after enumeration; other I/O failures remain errors with the affected path. Atomic-save errors identify creation, writing, flushing or replacement and the destination. Historical failed runs remain in the journal; fixes do not automatically repeat a billed request.

## Isolated task errors

Task discovery keeps invalid task IDs, invalid schedules, mismatched owners and
duplicate IDs visible as diagnostics without stopping unrelated valid tasks.
Duplicate IDs produce one blocked entry and none of their definitions may run.
The execution boundary rechecks the full catalog before starting a task, even
when an owner hint was warmed earlier. Diagnostic entries point to their actual
source conversation; their mutation and run controls are disabled until metadata
is repaired.

History read errors are returned on the affected task instead of being replaced
with an empty history. Other tasks remain available. No corrupt files are deleted
or rewritten to hide the failure. The single scheduler stays registered while
catalog errors exist, so repairing metadata can restore scheduled execution.

## Task list read cost

Each polling cycle first reconciles active/crashed runtime records, then loads
and parses each distinct owner conversation once. Archived state and all stored
run histories come from that cycle-local snapshot; the next poll always reloads
it. Histories are grouped by task ID once. Runtime recovery can still read/write
the affected conversation under its normal locks before the snapshot is taken.
The list does not cache message contents between polls or introduce a database.
