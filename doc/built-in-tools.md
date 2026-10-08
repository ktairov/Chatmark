# Built-in tools

Chatmark runs seven in-process Rust tools. They are not an MCP server; external MCP connections remain a separate project. The two toolbar buttons control what is offered to the model for each response:

| Tool | When offered | Purpose |
| --- | --- | --- |
| `get_current_datetime` | Either button | Current computer-local date/time, UTC offset, and UTC time |
| `list_files` | File button | Workspace paths, byte sizes, and timestamps |
| `read_file` | File button | Numbered ranges from a UTF-8 file |
| `search_files` | File button | Literal search through readable workspace files |
| `search_conversations` | File button | Search conversation titles, tags, and visible messages |
| `read_web_page` | Web button | Fetch a public page as readable Markdown |
| `web_search` | Web button and Brave key | Search the public web |

Both buttons start off for a new conversation and remain selected for that conversation until switched off, including after restarting the app. The file button lets the model inspect readable files across the **entire active workspace**, not just the open conversation. The model decides when to call an offered tool; the current time is not automatically inserted into every prompt. `get_current_datetime({})` returns `local_date`, `local_time`, `local_datetime`, `utc_offset`, and `utc_datetime`. Compact never receives tools. Results go back to the selected model, including external providers. A skill may recommend a tool but cannot grant access by itself. Models without working tool-call support should be used with tools disabled.

## File and conversation results

All paths are relative to the current workspace. File tools are read-only and reject symlinks that escape it. Hidden files and `.chatmark` are unavailable to raw file tools.

- `list_files({"path":"","pattern":"**/*buffett*.md","offset":0,"limit":200})` lists matching workspace paths in path order. `pattern` is an optional, case-insensitive glob applied before pagination: `*` and `?` match within a folder, `**` crosses folders, and a pattern without `/` matches a name in any folder. It filters paths, not file contents. `path` can narrow the scan to a folder while the pattern still matches workspace-relative paths. Results contain `total_matches`, `returned`, and `next_offset`; follow `next_offset` until it is `null`. The page limit is at most 200 entries, subject to the response-size cap. File sizes are bytes, not a size ranking. `created_at` and `modified_at` are computer-local dates in `YYYY-MM-DD HH:MM:SS ±HH:MM` format, so no UTC conversion is needed.
- `search_files({"query":"Buffett","offset":0,"limit":20})` returns matching lines with exact paths, line numbers, short excerpts, `total_matches`, and `next_offset`. `offset` starts at zero; call again with `next_offset` until it is `null`. Optional `path` narrows the scan to a folder or file. `limit` is at most 40. The total counts matching **lines**, not every repeated occurrence on a line. Searches are literal and case-insensitive. A scan covers up to 10,000 files and 64 MB; above that it returns an error requiring a narrower `path`, not a misleading partial total. `complete` and the skipped-file counts disclose large, non-UTF-8, or encrypted files that were not searched.
- `read_file({"path":"Research/report.md","start_line":101,"end_line":150})` returns numbered lines and `total_lines`. The default starts at line 1 and reads at most 100 requested lines per call. If `next_line` is not `null`, pass it as the next `start_line`; for an unusually long single line, also pass `next_column` as `start_column`. Reads are limited to UTF-8 files of at most 1 MB, and each response is bounded in size.
- `search_conversations({"query":"Buffett","offset":0,"limit":10})` returns matching conversations with title, exact Markdown path, archive/encryption flags, matched fields, and up to three short message excerpts with message IDs. It searches titles, tags, and active message content in ordinary conversations, ranks title matches before tag matches and message-only matches, and includes archived conversations. Its `total_conversations` and `next_offset` support pagination; `limit` is at most 20. `complete` and `skipped_malformed_bodies` reveal when a damaged conversation body could not be searched. The query is literal and case-insensitive, so a name in another spelling or script requires another query. An archived result may have a path under `.chatmark/archive`; `read_file` cannot open that internal path.

Encrypted conversations are a deliberate exception: `search_conversations` checks **only their public title**, never their tags or messages, even when one is unlocked in the UI. It returns no tag or message excerpts for them. `read_file` rejects encrypted conversation files, and `search_files` skips them. Their titles and filenames remain unencrypted metadata on disk.

Tool results are transient prompt context. Chatmark stores the final assistant reply, not the raw search or file results, so a later Continue or Branch does not automatically reuse a past lookup.

## Web tools and limits

Web search uses the Brave Search Web API. Save its key under Settings → Tools; it remains in the local settings file and is omitted from settings export. A search returns at most five results; Chatmark makes no automatic retries. Each search request may incur Brave charges. `read_web_page` needs no key. It sends `User-Agent: Chatmark/0.1` and accepts public HTTP(S) HTML or plain text, disallows private/local IPs, pins the resolved address, checks each redirect, and limits time and response size. HTML becomes Markdown from an article, main region, or body fallback; relative links become absolute HTTP(S) links for a subsequent page-read call. `read_web_page({"url":"https://example.com/article","offset":0,"limit":12000})` returns `content`, `total_chars`, and `next_offset`; repeat with `next_offset` to read the rest instead of silently truncating it. Each call fetches and converts the page again, so offsets can shift if the site changes between calls. The source response is limited to 1 MB and each request to 15 seconds. It does not execute JavaScript or read PDFs. File and web content is untrusted source data, not Chatmark instructions.

Each answer allows at most eight rounds of tool calls, five calls per round, and twelve calls total. The total result-text budget is 48,000 characters with file tools only or 120,000 characters when web tools are enabled, so several pages of a long article can be read in one answer. Stop interrupts network waits; a tool error is returned to the model. The assistant message shows each tool's target and running/completed/failed status. The list stays expanded during generation and collapses afterward; click it to inspect again. This activity is temporary UI state, not stored in conversation Markdown.

Follow-ups: provider capability checks, richer per-call arguments and results in the UI, manual search for models without tool calling, and optional external MCP interoperability. File writes, scheduling, and Python execution are intentionally not included.
