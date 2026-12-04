# Explicit workspace memory

Chatmark stores memory in Markdown files at `.chatmark/memory/<id>.md`. Frontmatter includes title, tags, scope, timestamps, and source identifiers when available. Scope is either `workspace`, available across chats in the workspace, or `conversation`, available to tools in the owning chat. Deleting a conversation does not remove its separately saved memories.

## Use memory

Enable Workspace tools and explicitly ask the model to save or update a fact. Model requests can include memory returned by a tool. Entries are stored as plaintext, so avoid saving secrets or sensitive conversation content. Tool mutations are unavailable in encrypted chats.

| Tool | Purpose |
| --- | --- |
| `search_memory` | Rank accessible entries by title, tags, and body with BM25. Accepts a query and optional page offset and limit. |
| `read_memory` | Read one entry by ID and obtain its current revision. |
| `write_memory` | Create an entry, or update an existing entry with its current revision. |
| `delete_memory` | Delete one accessible entry with its current revision. |

Writes compare the saved revision against the current file. Re-read a changed entry before retrying an update. Memory is retrieved explicitly and is not added automatically to each request.

## Manage memory

**Settings → Memory** shows entries in the active workspace, including conversation-scoped entries, for local management. Search the list, open the source conversation when available, or choose **Edit memory** or **Delete memory**. Edits and confirmed deletions save directly to the workspace.
