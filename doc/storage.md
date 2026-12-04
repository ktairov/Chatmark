# Storage, transfer, and encryption

## Workspace layout

```text
Workspace/
  conversation-or12ab3.md
  Research/
    follow_up-br456de.md
  .chatmark/
    archive/
    assets/<conversation-id>/
    skills/<skill-id>/SKILL.md
    memory/<entry-id>.md
    outputs/
    tasks/
```

Active conversations and articles are Markdown files in the workspace root or ordinary folders. An archived conversation lives in the flat `.chatmark/archive/` folder. Its metadata retains the original folder for restoration. Copied attachments live in `.chatmark/assets/<conversation-id>/`.

A conversation filename uses a normalized title of up to 12 characters, followed by `-or` for an original or `-br` for a branch and at least five characters derived from the ID. Collisions extend the ID suffix. The full frontmatter ID identifies the conversation. Renaming or moving it preserves that ID. A clone receives a new ID.

Workspace listing and search scan files. ID lookup uses an in-memory path cache and validates a cached path before using it. File writes use revision checks and atomic replacement. Folder and attachment paths are checked against the workspace boundary.

## Markdown format

Chatmark uses `chatmark_version: 1`. YAML frontmatter records the conversation ID, title, dates, folder, archive and protection flags, model selection, tags, and other metadata. The system prompt and context settings are stored in the body.

```markdown
---
chatmark_version: 1
id: 3076ac2d-1d24-483a-bd2c-095a5a9ea3ca
title: Example conversation
---
<!-- chatmark:message {"id":"message-one","role":"user","created_at":"2026-12-04T10:00:00Z"} -->
Summarize these notes.
<!-- /chatmark:message -->
```

The role comes from the JSON marker. Each message body can contain ordinary Markdown headings. Message metadata can include reasoning, attachments, the provider and model, usage, errors, and state. An optional `content_bytes` field identifies the UTF-8 body boundary. The reader validates that boundary against the closing marker and falls back to structural parsing if the hint no longer matches.

Hidden message states preserve source text for supported restore operations. Editing a message replaces its text. Live replies accumulate in memory and are written when the turn completes, stops, or fails. A crash can lose a reply that has not been saved.

Articles use the same file format and carry `article_source` metadata linking them to the conversation and message that created them. **Export article Markdown** writes the article text without Chatmark metadata.

Task definitions are stored in the owning conversation's `tasks` frontmatter. Completed records are stored in `chatmark:task-run` comments, and generated messages carry `task_id` and `run_id`. The workspace's `.chatmark/tasks/` holds runtime state. See [scheduled tasks](scheduled-tasks.md).

## Encrypted conversations

The body, system prompt, context, and copied attachments are encrypted with XChaCha20-Poly1305. Each conversation has a random 32-byte content key. Argon2id derives a wrapping key from the password using a 16-byte salt, 64 MiB of memory, three iterations, and parallelism of four. Changing the password rewraps the content key.

Frontmatter remains readable, including the title, dates, folder, tags, and model metadata. Remove task definitions before encrypting. Files linked by external path retain their original protection. Unlocking makes the conversation available in application memory until it is locked.

## Application settings

On macOS, settings are stored under `~/Library/Application Support/com.chatmark.desktop/` by default. Set `CHATMARK_CONFIG_DIR` to override the directory for a separate installation or test.

| File | Contents |
| --- | --- |
| `settings.json` | Workspace list, provider settings, user preferences, and API keys. |
| `auth.json` | ChatGPT Plan sessions. Antigravity manages its own login in the CLI. |
| `native-state.json` | Recent conversation and model selection per workspace, pane sizes, and workspace tool settings. |
| `native-window-state.json` | Window size and position. |

Settings export removes credentials and custom HTTP headers. Configure those again after importing. To transfer an entire workspace, copy its Markdown files and hidden `.chatmark/` directory. Single-conversation export can include copied attachments in an adjacent `assets/<id>/` folder. Links to files outside the workspace may need updating on a different computer.
