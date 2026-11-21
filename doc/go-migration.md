# Go / MyGo migration preview

Branch: `codex/go-mygo-migration`. The Tauri baseline is
`9a152e295006532e6000e4af77c013d9de952833`.

The daily-chat, settings, organization and context migration slices are implemented. This is still not
a feature-complete replacement.
The existing React/Rust application and its build remain available. The native
application uses Go 1.27.3+ and MyGo v0.7.4, matching the Plainmark migration
reference. MyGo renders the controls and Markdown directly; no webview or IPC
bridge is used.

The daily-chat slice now includes title changes, message editing and guarded
Undo, Regenerate (the old response stays excluded in the file), Continue with
provider/model identity checks, collapsible thinking and automatic following while at the end of the chat.
Cmd/Ctrl+Enter sends or saves an edit, Escape cancels an edit or stops generation,
Cmd/Ctrl+F focuses title search, F2 renames, and Cmd/Ctrl+Alt+Z undoes a saved change.
Editing marks subsequent messages as inconsistent, matching the original UI.

The implementation follows `/Users/user/Projects/Plainmark/MIGRATION_GUIDE.md`
and its desktop ownership pattern: domain packages do not import UI widgets,
workers capture their inputs, and UI updates go through `Window.Update`.

## Run and build

From `src/`:

```sh
go run ./cmd/chatmark /absolute/path/to/a/test-workspace
# Or start without a workspace and choose a folder in the application:
make native-dev

make native-test
make native-build
make native-package
```

`native-build` builds an ad hoc signed `Chatmark Go Preview.app` for the
current Mac architecture, under `src/build/native/darwin-<arch>/`.
`native-package` creates a universal Apple Silicon and Intel app and a
drag-to-Applications DMG under `src/build/native/darwin-universal/`.
Each invocation reserves the next patch number in `src/mygo.json` before
building. The bundle's short version, build version and DMG filename use that
number. The preview has its own app identifier and build counter.

For a macOS build with a signing identity available locally, use
`go run ./tools/buildapp -platform darwin/universal -dmg -sign "Developer ID Application: …"`.
The Make targets use ad hoc signing for local testing. Developer ID signing
and notarization need separate release verification.

For Ollama, enter its base URL (default `http://localhost:11434`) and an installed
model ID. For OpenAI, select `openai` and use `https://api.openai.com/v1` and a
chat-completions model. OpenRouter and compatible endpoints can use the same
protocol with their own base URL/model/key. Model catalogs are available for these protocols. Provider capability checks
are not ported. A model requiring Responses API is not supported by this adapter.

Optional environment variables:

```sh
CHATMARK_MODEL=model-id go run ./cmd/chatmark /path/to/test-workspace
# CHATMARK_BASE_URL selects the OpenAI-compatible protocol when set.
# CHATMARK_API_KEY supplies a key for the current process only.
```

The preview reads the original `settings.json` schema from the original app's
configuration directory (`~/Library/Application Support/com.chatmark.desktop/`
on macOS). The Settings window edits providers, API keys, custom HTTP headers,
enabled/default models, language, six original day/night palettes, interface and
reading fonts, sidebar and reading text sizes, and reading width.
Save writes atomically with `0700` directory / `0600` file permissions on Unix;
Cancel leaves the file unchanged. Unknown settings/provider fields, including
model names, context windows, thinking options and unrelated service keys, survive
round trips. Stale settings snapshots, corrupt JSON and symbolic links are rejected.
`auth.json` is not read or changed. Providers whose inference is not ported are
preserved and explicitly marked unavailable.

Native navigation is stored separately in `native-state.json`: last workspace,
last active chat per workspace, provider and model. Chat identity is used to
recover renamed/moved files. Navigation writes are serialized and drained on
shutdown; drafts, message text, API keys and decrypted material are not included.
A command-line workspace overrides restoration.

Use `CHATMARK_CONFIG_DIR=/path/to/isolated-config` for isolated testing. Environment
credentials remain process-local unless entered and explicitly saved in Settings.
Start with a disposable copy of a workspace when evaluating the preview.

## Workflow contract

| User action | Native behavior and failure handling | Go owner | Verification |
| --- | --- | --- | --- |
| Open workspace | Scan active `.md` files recursively, skip hidden directories/symlinks, report malformed files; no import or conversion | `internal/workspace` | Path, symlink and hidden-directory tests; packaged macOS launch |
| Find/open chat | Search titles/tags and visible message text, display native Markdown and collapsible reasoning; encrypted chats expose metadata only | `internal/desktop`, `internal/conversation` | Native control tests and macOS pointer input |
| Create chat | Start with an in-memory draft. The first send or explicit saved edit atomically publishes the UUID-named v1 Markdown file | `internal/workspace` | Reopen tests and native macOS creation |
| Send text | Confirm user message is saved before HTTP; select active context, respect system/summary/exclusion flags | `internal/provider`, `internal/desktop` | Request inspection with local HTTP fixtures; native Send button |
| Receive response | Stream Ollama, OpenAI-compatible, Anthropic, Gemini or ChatGPT Plan. Save text, reasoning and reported token counts on completion or error | `internal/provider` | Both protocol tests, malformed/truncated/error streams, native mock response |
| Stop | Cancel request, persist partial text and interruption/error metadata | `internal/desktop` | Stop button against a streaming HTTP test server; cancellation test |
| Save conflict | Reject stale content hashes, retain reply in memory; allow copying, loading disk version for review, then retrying | `internal/workspace`, `internal/desktop` | External edit and retry integration tests |
| Switch chat/workspace | Keep drafts in memory and restore workspace, chat and model on restart. After the outgoing message is saved, unencrypted chats in the same workspace can generate independently | `internal/desktop`, `internal/settings` | Restart, moved-chat and explicit-workspace override tests; packaged macOS restart |
| Close/quit | Guard unsent drafts and pending writes; cancel active response and keep window open until it is saved | `internal/desktop` | Guard exercised by integration tests; OS shutdown behavior still pending |

Existing message body bytes and unknown message/header metadata are preserved
when appending. Editing replaces only the affected message frames and updates
subsequent inconsistency markers. Rename changes the title while keeping the file
path and ID stable. Saved changes have guarded, in-memory Undo; later replies are
preserved. Provider/model selections used for generation are saved in the original
frontmatter fields. YAML formatting may be normalized.
Messages written by Go include the original UTF-8 `content_bytes` framing hint.
The reader also handles legacy frames and stale hints after external edits.

Message-body workflows require unlocking encrypted chats. Archived chats and
chats with legacy tool messages remain read-only. Active unencrypted chats
with valid schedules support normal conversation actions.
Public metadata can be organized and owned files moved to the system Trash
without decrypting the body.
New conversations use text inference without tools.

The revision check and rename are not an interprocess lock or protection against
concurrent external path replacement. Use one writer per chat, as in the original
application. Drafts and an actively streaming response are in-memory; a process
crash can lose them. Atomic saves preserve existing file permissions.

## Remaining migration

| Area | Remaining work |
| --- | --- |
| Conversation operations | Remaining message lifecycle actions such as soft deletion/restoration |
| Providers | Live-account verification, model-specific thinking capability discovery, cost reporting and advanced provider-specific recovery |
| Automation | Background registration outside macOS and further task context/notification parity |
| Attachments and content | Clipboard image input, other binary document formats, and attachment content in Compact |
| Presentation | Custom shortcut overrides, remaining layout preferences, and window geometry restoration |
| Packaging | Developer ID signing and notarization acceptance, Linux and Windows distribution |

Do not remove legacy sources until these workflows have acceptance coverage.

### Native provider connections

Anthropic uses the Messages API, Gemini uses streaming GenerateContent, and
ChatGPT Plan uses the public Responses API with Sign in with ChatGPT. Manage the
ChatGPT account in Settings → Providers after saving the connection. The Go
client uses the original owner-only auth.json format and renews eligible expired
sessions. The client retries eligible rate-limit and temporary server
responses before streaming begins. Thinking mode is saved in the conversation
and can be selected in a scheduled task when the model offers modes.

An active reply can continue when the user opens another unencrypted chat in
the current workspace. Each reply saves to its own conversation. Select its
chat to stop the reply or recover a save conflict. Workspace switching and
organization operations wait until the replies and pending saves are resolved.

## Verification performed

```sh
cd src
go test ./...
go vet ./...
go test -race ./...
go run github.com/egoist/mygo/cmd/mygo@v0.7.4 vet .
cargo test --lib --manifest-path src-tauri/Cargo.toml
make native-build
```

All Go checks and all 356 Rust tests passed. Native widget tests exercise Unicode
input, actual Send/Stop clicks, Markdown rendering, persisted partial replies,
failed user-message saves, conflict recovery, editing/Undo, Regenerate/Continue,
settings Save/Cancel, restart restoration and following system theme changes. A rendered widget screenshot
was visually inspected. The packaged macOS app was launched with isolated test
data and exercised through native pointer/clipboard input and a loopback mock
provider. The daily-chat/settings acceptance pass also exercised Cmd+Enter,
rename, edit/Undo, Continue, Regenerate, catalog refresh, saved Russian/dark
appearance and restoration after restarting the packaged app. Live inference with
external providers has not been verified.

`internal/conversation/testdata/native-v1.md` was written by Go. Rust's
`go_fixture_is_readable_by_rust` test reads it and verifies a full Rust round trip.
`rust-v1.md` was rendered by the original Rust code and is read/appended in Go
tests. Refresh the latter explicitly when changing the format:

```sh
CHATMARK_NATIVE_FIXTURE_OUT="$PWD/internal/conversation/testdata/rust-v1.md" \
  cargo test --lib --manifest-path src-tauri/Cargo.toml go_fixture_is_readable_by_rust
```

To capture the native widget test's rendered image:

```sh
CHATMARK_NATIVE_SCREENSHOT=/tmp/chatmark-native-preview.png \
  go test ./internal/desktop -run TestNativeComposerStreamAndReopen -count=1
```

`internal/settings/testdata/native-settings.json` was serialized by the Go settings
writer and is parsed by Rust's `native_go_settings_preserve_the_rust_schema` test.
Go tests additionally check unknown-field/credential preservation and settings
conflict handling. Original keybinding/font/layout fields remain intact even
where their native controls have not yet been implemented.

## Organization slice

The native sidebar now has a folder tree, chat/folder drag-and-drop, folder
creation/rename/move/trash actions, pinning, tags with exact `tag:name` search,
global tag removal, active/archive views, and full-text search over visible
message content. Root-relative Markdown links and stable `chatmark://conversation/`
links open chats/messages; the latter survive file moves.

Archive remains flat under `.chatmark/archive`; restoring uses the saved folder.
Archiving disables task definitions and clears pins. Public metadata operations
preserve encrypted bodies exactly and do not unlock a chat. Trash uses the system
Trash for the selected file/folder and owned copied-assets directories; external
linked files are not touched. Filesystem moves reject escaping paths, symlinks,
collisions and cycles. Folder moves also remap archived folder references.

## Branches, context and reversible Compact

Each active supported message can start an independent branch. The new document
has its own ID, retains the source folder/tags/settings and history through the
chosen message, and records `parent_conversation_id` / `forked_from_message_id`.
The source button opens the original chat/message. Branches discard task-run
journals and task/article definitions. Branching at a summary also retains its
hidden source graph so nested ranges remain restorable.

Context membership is independent of visibility: exclude/include an individual
active message without deleting it, toggle the system prompt and inclusion of
summaries, or show hidden messages for inspection. These choices use the existing
context JSON schema, preserve unknown fields, and support guarded Undo. Internal
message links can reveal hidden originals without changing their state.

Select one continuous range of active, included messages and choose **Compact
selected**. Compact uses the currently selected provider/model and the configurable
Compact instructions in Settings. The request presents every selected role as
transcript data under a dedicated summarization prompt. A generated summary is
inserted before the original frames; originals retain their content bytes and
metadata and change state to `compacted`. The summary records source IDs, prompt,
provider/model and estimated token counts. Hidden originals are not sent in normal
model context or indexed by text search.

The original quality checks reject empty handoffs, catastrophic length reduction
for large inputs and lost meaningful tables. A rejected handoff is retried once;
failed, cancelled, truncated or twice-rejected generations leave the original
range unchanged. These checks do not guarantee semantic fidelity. A disk conflict
keeps the generated summary in memory; retry requires unchanged source messages
and a fresh revision. The user can copy or discard a pending summary.

**Restore range** removes the active summary and reactivates its saved sources,
including nested summaries in the proper order. Missing-source graphs are refused
without dropping the summary. A stopped/failed Compact never leaves half-compacted
messages on disk. Structural Compact/Restore use Restore range rather than the
single-edit Undo history.

Validation now includes 52 Go test functions (plus protocol/retry subtests), vet,
race checks, MyGo native-UI vet, and 356 Rust tests. Rust reads the Go-generated
`native-compacted.md` and `native-branch.md` fixtures and verifies a full round trip.
Native macOS acceptance used an isolated copy of the application, temporary data
and a loopback mock provider: folder creation, pointer drag, tags, archive/restore,
message links, context exclusion/Undo, branching/source navigation and actual
Compact/Restore button input were exercised. Live external inference is still
unverified.


## Passwords, attachments and portable copies

Use **Set password**, **Unlock**, **Lock**, **Change password** or **Remove
password** on the conversation. Unlocking makes the body available in the open
conversation, and writes encrypt it before replacing the Markdown file. Search
reads only public metadata on disk for encrypted conversations. A protected
branch gets its own password, key and copies of the source attachments. The
Rust and Go implementations share the Argon2id parameters, wrapped key format,
XChaCha20-Poly1305 body block, and attachment format.

Passwords and unlocked conversation content are held in process memory. Go and
the native UI do not guarantee erasure of all memory copies. Moving between
conversations drops the unlocked view. A protection change on a chat with
copied attachments spans multiple files. After a crash during conversion,
unlock the conversation to complete encryption of the attachments before using
the workspace in the Rust client or exporting it. Password protection does not
erase earlier copies, backups or external linked files.

Use **Attach files** to add images or other files, either copied into the
workspace or linked by path. Image previews open on request. **Save attachment**
writes a separate file at a location you choose. Copied images and UTF-8 plain
text can be sent as model context with compatible models. Linked files stay
available locally and are never read automatically into a model request. Compact
uses message text. The preview limits a file and total attachment payload sent
to the model to 32 MiB and a package of copied attachments to 128 MiB.

**Import conversation** in the File menu accepts Chatmark Markdown plus
`assets/<conversation-id>/` beside the file, or assets in the original
workspace layout. Duplicate IDs are rejected. Imports containing scheduled
task definitions are currently rejected. **Export conversation** preserves
existing encryption. **Export decrypted copy** is a separate action on an
unlocked conversation and includes decrypted copies of owned attachments.
Exports use a sibling `assets/<conversation-id>/` directory, so keep it with
the Markdown. Choose a different destination if it already contains this chat's
asset directory.

Interoperability tests read a Go-encrypted chat and asset in Rust, and a
Rust-encrypted chat and asset in Go. Workspace tests cover password changes,
protected writes, branches, asset conversion recovery, and encrypted and
decrypted export/import round trips. Desktop tests exercise the native password
controls with test data. Model attachment encoding is verified locally.

## Workspace tools and skill guidance

Enable **Workspace tools** on a conversation to give the selected model access
to public workspace files, installed skills, saved memory from the workspace or
current conversation, public web pages and sandboxed Python. The opt-in persists
per workspace and chat. The model can list files using a glob and search file
content using BM25 or a literal phrase. It can read numbered UTF-8 or PDF text
ranges from workspace files, generated outputs and copied attachments belonging
to the current unprotected chat. Reads exclude hidden paths, symlinks and
encrypted bodies.

Public HTTP(S) reads support HTML, text and PDFs with sequential pagination or
BM25 selection. HTML is converted to Markdown. Add a **Brave Search API key**
in Settings to enable web search. PDF extraction uses macOS PDFKit in a
separate process. It returns page headings and extracted text. OCR and
password-protected PDF support are outside the current preview. Python 3.14
runs with an individual WASI instance per call, access to its bundled standard
library and limits of 256 MiB guest memory and 10 seconds of execution.

Select **Allow file and memory changes for next reply** in an unprotected
conversation and explicitly ask for the change. This expires after one reply.
File changes are confined to `outputs/`, which is stored in
`.chatmark/outputs/`. A memory update or deletion requires the current
revision and respects the entry's workspace or conversation scope.

**Select skills** accepts installed skill folder IDs. The saved selection uses
Chatmark's existing context metadata. Selected skills can supply guidance even
with tools disabled. Dynamic skills grant read access to their own package
resources during that response. Scripts are never executed. Compact keeps its
separate summarization request.

Tool calls run only after the provider completes the call round. Calls and
results stay in memory. Each response allows up to 25 tool calls and a cumulative tool-result budget.
Cancellation stops further calls. Tests exercise fragmented
OpenAI tool calls, Ollama tool messages, cancellation, workspace boundaries,
and memory and skill access scopes with local fixtures.

With Workspace tools enabled, select **Allow article creation for next reply**
and ask the model to save an article. The permission is consumed by the next
generation. It is available for unprotected conversations and lets the model
create new Chatmark Markdown documents inside the workspace. Identical calls
from the same response reuse the same article. Source metadata reconstructs the
article card on the response, and the article links back to the source message.
**Export article Markdown** saves visible content as plain Markdown outside the
workspace. The desktop integration test covers authorization, creation, source
metadata, plain Markdown export and permission expiry using a local provider.

## Scheduled tasks and headless execution

Open **Scheduled tasks** in the sidebar, then choose **Schedule current
conversation**. Select a saved provider and model, enter the instruction, and
choose a local daily or weekly time or a whole-minute interval. **Run now**
also works while a schedule is paused. The workspace task list shows the
latest run and its outcome. Use **Refresh** to see runs started outside
the window. Pausing or removing a schedule keeps existing reports.

Definitions and completed runs use the existing Chatmark Markdown formats.
Reports are saved to the source conversation. Monitor mode uses the latest
successful report as a baseline when enabled and records unchanged runs
without adding new messages. The original discussion is frozen to the message
selection and filtered against the current conversation context. Task settings
can enable workspace and web tools independently. Workspace changes require
an explicit instruction in the saved task. Encrypted and archived conversations
are excluded from scheduling.

On macOS, **Enable background scheduling** installs a per-user LaunchAgent
for the Go preview. Keep the built application in a stable location. It checks
known workspaces every minute even with the window closed, defers during dark
wake or when there is no usable default network route, and runs the most recent
eligible schedule slot. Slot IDs and advisory lock files match the legacy app,
so reopening a workspace or encountering the same slot after wake does not
duplicate the provider request. Use **Disable background scheduling** to
remove the preview's agent.

The same executable can run a saved task or check for due slots without opening
a window:

```sh
./chatmark-go-preview run-task --workspace /path/to/workspace --task UUID
./chatmark-go-preview scheduler-tick --workspace /path/to/workspace
```

Use `--config /path/to/settings.json` for isolated runs. Background processing
currently uses the Go preview's supported Ollama and OpenAI-compatible protocols.

## Native interface

The sidebar, conversation header and composer follow the Tauri layout.
Settings, workspace forms, password prompts and task forms use the same
modal structure and form controls as the Plainmark reference. The conversation
header's actions menu contains archive, pin, move, export and protection.
The composer opens the provider and model controls from the current model label.
The workspace picker sits in the sidebar footer. The sidebar divider is
resizable and its width and visibility are restored with the session.

## Markdown and long conversations

Message Markdown uses the baseline-aware TeX-to-SVG adapter from Plainmark.
It renders inline and display math, including numeric expressions and TeX
bracket delimiters. Prices and fenced code keep their literal text. Unsupported
formulas fall back to visible TeX. MyGo renders labeled code with syntax
highlighting, selection, horizontal scrolling and a per-block copy action.
GFM tables wrap long cell values and scroll horizontally when wide. List
shorthand and line breaks in table cells are rendered without executing HTML.
The message **Copy** action, edits and exports keep the original Markdown.

A virtual list lays out only the messages near the viewport. It follows the
latest reply while the end is visible, keeps the current position while
reading older messages, and can reveal an arbitrary linked message. A native
control test covers a 1,200-message conversation, an internal link to an
older hidden message, an incoming reply and scrolling back to the latest message.
