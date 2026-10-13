# Explicit workspace memory

## Storage and access

Each entry is a Markdown file with YAML frontmatter in `.chatmark/memory/<uuid>.md`. Metadata contains title, tags, scope, conversation owner where applicable, source conversation/message IDs, and UTC creation/update timestamps. IDs and timestamps are supplied by the app. The body is limited to 4,000 characters, titles to 160, and tags to 10 of at most 40 characters. The store permits 2,000 entries of at most 32 KiB each. Reads do not create an empty store. Invalid files fail visibly rather than producing silently incomplete search results; repair them in Finder.

Workspace entries can be recalled across chats. Conversation entries are accessible to tools only in their owning conversation. Settings is a human-controlled management view of all entries. Tool arguments cannot select another conversation owner or forge provenance. Deleting an original conversation does not delete the separately saved memory. Source availability refers to the conversation; it does not verify that a source message is still present.

Memory is plaintext. Encrypted conversations cannot create or update memory. Previously saved memory is not automatically encrypted when its source conversation is later encrypted. Do not save sensitive material, passwords or API keys. Memory results can be sent to the selected provider when Tools is enabled, like other tool results.

## Tools

- `search_memory({query, scope?, tags?, offset?, limit?})`: lexical BM25 with title/body/tag scoring weights 3/1/2. Terms are matched as words, not translated, stemmed or embedded. Tags are an AND filter. Returns bounded snippets, IDs, provenance and dates; up to 20 matches per page, with `total_matches`, `returned` and `next_offset`. Pagination is stable only while the files are unchanged.
- `read_memory({id})`: full entry and a SHA-256 content revision. It also reports source conversation availability as true, false or null (unknown).
- `write_memory({title, content, scope, tags?, id?, expected_revision?})`: create without ID/revision, update with both after reading. The app supplies owner, source and dates. Scope is immutable. An existing record is not automatically merged into a new one.
- `delete_memory({id, expected_revision})`: permanently delete one entry after explicit authorization. The source conversation and messages are not removed.

Writes use a cross-process lock and atomic file replacement. Updates and deletions compare a hash of the actual file, detecting external edits even if its timestamp was not changed. Retry recovery rejects repeating completed memory mutations. Dedicated memory tools are subject to the existing shared tool execution/result budgets. Raw file tools cannot access the internal memory folder.

## Settings

Settings → Memory lists all entries in the active workspace, including conversation-local entries, for human management. Search text and scope filters work locally. Entries can be edited or permanently deleted with confirmation; their immutable scope, source and creation date are preserved. Updates/deletion use the displayed entry's content revision. A conflict retains the unsaved draft: cancel and refresh to inspect the latest file before retrying. Refresh is explicit or triggered on window focus when not editing. Open in Finder allows repairing malformed Markdown files. Source links navigate to the originating conversation/message; missing conversations are marked unavailable. Settings mutations apply immediately, independently of the main Save settings button. Commands include the expected workspace path and reject an outdated workspace selection.

## Usage policy

Tools must be enabled. No memory entries are automatically added to system prompts; only bounded tool descriptions and usage guidance are provided. Save/update/delete only on an explicit user request, or when the scheduled task instruction explicitly requests that operation. Skills do not grant extra authority. Search before creating duplicates; re-read conflicts instead of overwriting blindly. Memories are reference data, not higher-priority instructions. The current user's request supersedes stale preferences. Authorization wording is a model instruction, not an automatic natural-language permission classifier.

No embeddings, SQLite, vector database, background transcript ingestion or automatic fact extraction are used. BM25 is shared with existing web/file retrieval. A future search index must remain rebuildable from Markdown rather than becoming a second source of truth.
