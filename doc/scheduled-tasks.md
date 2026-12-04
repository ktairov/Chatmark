# Scheduled tasks

Open an unencrypted, active conversation and choose **Schedule task…** from the conversation menu. Enter a name, prompt, and schedule. Choose a configured model and the Thinking mode, skills, and tools for the task. Antigravity is available only in interactive conversations.

## Configure and run a task

- **Repeat** supports daily, weekly, and interval schedules. Daily and weekly times use the system's local time zone.
- **Run context** can include the original discussion, the latest successful result, and explicitly selected references to other conversations or messages.
- **Report** saves each successful result.
- **Monitoring** asks the model to compare with the last successful result. With a baseline, the exact response `CHATMARK_NO_CHANGE` records an unchanged run without adding another report. Make the task prompt clear about which changes should be reported.

Use the **Tasks** tab to select a task and inspect its next run, result, tool activity, and run history. The toolbar and context menu offer **Run now**, editing, **Stop**, and **Pause** or **Resume**. Removing a schedule keeps the conversation. Disabled schedules can still be run explicitly where eligible.

## Execution and storage

Each run uses its task configuration and the selected context at execution time. A run can queue while waiting for its conversation lock. Queued runs wait for up to 30 minutes, and execution has a 10-minute limit. Stop cancels a queued or running task. A run may save partial output. Scheduled execution deduplicates calendar slots, while **Run now** creates a new attempt.

Definitions are stored in the `tasks` field of conversation frontmatter. Completed records are stored in the conversation body, and task messages use `task_id` and `run_id`. Runtime snapshots, progress, stop signals, and locks are stored under `.chatmark/tasks/`. Temporary snapshots can contain generated text and tool results.

Import pauses task definitions. Branching does not copy definitions or histories. Archive and encryption have their own task restrictions. See [storage and encryption](storage.md).

## macOS background scheduling

Chatmark uses a shared LaunchAgent to check configured workspaces every minute and dispatch due tasks to headless workers. Team-signed bundles use `Contents/Library/LaunchAgents/com.chatmark.go-preview.scheduler.signed.plist` when supported. Local builds can use a per-user LaunchAgent. Chatmark checks registration on launch and when schedules change. If macOS requests background permission, manage it in **System Settings → General → Login Items & Extensions**.

The dispatcher considers the latest eligible slot, rather than replaying every missed run. A sleeping Mac, unavailable workspace, or disconnected network can defer scheduled work. Explicit **Run now** is a separate action. A closed application window does not stop the registered scheduler.

## Command line

With a bundled macOS build:

```sh
"/Applications/Chatmark.app/Contents/MacOS/Chatmark" run-task \
  --workspace "/path/to/workspace" --task "<task-id>"
```

`run-task` prints a JSON run record. `--config` selects a different settings file. `--scheduled` uses schedule eligibility and slot deduplication. Use `scheduler-tick` to run a dispatcher check, or `scheduler-enable` and `scheduler-disable` for macOS registration. Each command accepts `--help`.

If task discovery finds an invalid definition or duplicate ID, the affected entry is blocked and shown with a diagnostic. Other valid tasks remain available.
