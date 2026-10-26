# Workspace skills

Documentation reviewed on 2026-10-26. This describes current behavior; remaining work is tracked only in the [roadmap](roadmap.md).

## Packages and installation

Install a normal folder under `.chatmark/skills/<id>/` in the active workspace. Settings → Skills lists packages, previews instructions, refreshes the catalog, opens Finder and edits defaults for new conversations. File creation, editing and deletion happen outside the app; there is no built-in package manager.

```text
.chatmark/skills/
  config.json
  web-app-architect/
    SKILL.md
    references/project-brief.md
    assets/sample.json
    scripts/check.py
```

The folder name is the stable lowercase slug ID. YAML `name` is a human-readable label and may differ from it; `description` describes when the skill applies. This is Chatmark's behavior, not a guarantee that another application's skill loader accepts the same metadata.

```md
---
name: Web App Architect
description: Design practical web application architectures from requirements.
---

Read references/project-brief.md when project details are needed.
```

Defaults are workspace-local IDs in `.chatmark/skills/config.json`. Missing folders mean an empty catalog, not a migration. Opening Finder creates the skills directory if necessary. Invalid packages remain visible with an error. IDs, path components and symlinks are checked on the backend.

## Manual selection

Use the Skills icon or type `/`. Up/Down selects, Enter confirms and Escape/outside click dismisses; choosing does not send a message. Repeated slash selection works. Chips support **Next reply** and **Conversation**, plus removal. Defaults appear as persistent chips in new conversations.

Permanent IDs live in the conversation's body context; one-shot IDs belong to the user message. Add to chat keeps the one-shot selection attached for later generation. Generate and Continue read a fresh instruction snapshot at the start of the operation; file edits do not change an ongoing request or its retries. Missing/invalid selected packages fail explicitly rather than silently omitting guidance. Compact does not inherit conversation skills.

Manual selection loads the instruction body and base path even with Tools off. It does not automatically read every supporting file. With Tools on, the model can read needed text/PDF resources via authorized file tools. Selected IDs in encrypted chats are inside the encrypted body, but package files themselves are plaintext.

## Dynamic loading and resources

`list_skills` discovers names/descriptions with pagination; `load_skill` loads instructions and a bounded manifest. Dynamic selection applies to the current answer, not saved conversation defaults. Repeated loads do not duplicate guidance. Limits are eight active skills, 16 KiB per `SKILL.md` and 32 KiB combined guidance including manual selections. Resource reads use separate tool budgets. See [tool contracts](built-in-tools.md#skill-discovery-and-resources).

Additional resources are read on demand using exact returned paths. Reading `scripts/check.py` does not execute it. Bundled Python is a separate restricted tool, not full compatibility with arbitrary Codex/OpenCode scripts or dependency installation. A skill cannot enable tools or override file/memory permissions. Ordinary resource text is data, not automatically promoted to system instructions.

Conversation export/import preserves selected IDs, not an installed copy of every package. Install matching packages in the destination workspace. Hashes of the actual instructions used by an answer are not yet stored; missing-package errors must not be confused with detecting all subsequent edits to an existing package.
