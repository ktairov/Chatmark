# Chatmark user guide

## Open a workspace

A workspace is a folder containing Chatmark conversations. Use **File → Open Workspace…** to select a folder, or **Manage Workspaces…** to create, open, or remove a workspace from the list. Removing a workspace entry leaves its files on disk. Recent workspaces are also available from the File menu.

If a workspace becomes unavailable, reconnect the disk or restore the directory, then retry opening it. Chatmark can also open a different workspace. Export any unsaved recovery items before switching if you need to keep them.

## Choose a provider

Open **Settings → Providers** and add a connection. Select the models you want in the model picker. **Default model for new conversations** applies to new chats, and each chat can use a different model. Refresh the catalog after changing a server or account. Ollama can refresh its catalog in the background.

- **API providers.** Configure the endpoint and API key required by the service. Use OpenAI-compatible for a server that exposes that API.
- **ChatGPT Plan.** Save the connection first, then reopen its settings and use **Continue with ChatGPT**. See [ChatGPT Plan](chatgpt-provider.md).
- **Google Antigravity (ACP).** Install the official `agy` CLI and sign in with `agy acp --login`. Add **Google Antigravity (ACP)**, use **Check Antigravity connection**, and select **CLI default** in the chat. Antigravity manages the account, model, quota, and its own session history. This provider is for interactive, unencrypted chats. It uses no Chatmark workspace tools, skills, or scheduled tasks. [Antigravity ACP documentation](https://antigravity.google/docs/cli/acp)

## Organize and edit conversations

- **New Conversation** opens a draft. The first saved message creates the chat and supplies its initial title.
- Use Cmd/Ctrl+F to find text within the open chat. Enter and Shift+Enter move between matches, and Escape closes the find bar.
- Use folders, pins, and tags to organize chats. Use Cmd/Ctrl+K to search conversations by title or message text. Use `tag:name` to match a tag exactly. The sidebar can sort conversations and tasks by **Updated**, **Created**, or **Title**.
- **Archive** moves a conversation out of the active list. **Restore** returns it to the conversation tree. **Move to Trash** sends the selected files to the system Trash.
- **Branch** creates a conversation from a selected message. **Clone** creates a separate copy of the conversation with its own ID and a title indicating the clone. Use either to experiment independently.
- **Edit** opens the inline Markdown editor. **Undo change** in the conversation menu reverses the last supported change. **Restore Hidden Messages** brings back restorable messages.
- **Copy** copies the original Markdown. **Copy link** in the conversation menu copies the stable conversation address. See [conversation links](conversation-links.md).

## Compose a message

Use **Attach a copy** to keep an attachment inside the workspace. Use **Add reference** or `@` to include another conversation or message in the request. Image support depends on the selected provider and model.

The composer supports shortcuts for sending and inserting a new line. The default bindings are **Enter** to send and **Cmd/Ctrl+Enter** for a new line. Change them in **Settings → Keybindings**. Resize the composer, inline editor, or system prompt area by dragging its edge. Chatmark remembers their sizes.

The **Context** panel previews the messages available to the model. You can exclude individual messages and set whether the system prompt and summaries are included. Open **System prompt** above the chat to edit that conversation's instructions.

## Generate and reuse replies

**Stop** ends generation. Chatmark saves the visible partial response when possible. **Continue** resumes an eligible reply with its original provider and model. **Regenerate** requests a new answer based on the conversation context. Thinking controls depend on the selected model.

An explicit stop is shown as a quiet **Response stopped** label. Generation failures appear beside the affected response with a short explanation and an eligible **Continue response** or **Retry response** action. **Details** adds the operation, provider/model, save result and original diagnostic text; **Copy diagnostics** copies these details with configured secrets and URL credentials/query parameters removed. Simple validation messages have no empty Details button.

If a response cannot be saved, a persistent notification and the pending-reply controls remain available. **Retry saving** writes the retained reply without making another model request. If another program changed the chat, review the disk version before retrying.

Enable **Workspace tools** for supported API providers to use files, Python, memory, or public web tools. Model input can include tool results. Select a skill for **Next reply** or **This conversation**. Use **Compact** to ask for a detailed Markdown handoff you can carry into a new conversation. See [built-in tools](built-in-tools.md) and [skills](skills.md).

If tools are enabled on an eligible conversation, ask the model to save an article. The article appears as a separate workspace document. Open the article from its card or export its plain Markdown.

## Schedule and protect conversations

Choose **Schedule task…** from the conversation menu to create a report or monitoring task. Manage runs, pause or resume schedules, and review results in [Scheduled Tasks](scheduled-tasks.md).

Choose **Encrypt conversation…** to protect the conversation body and copied attachments with a password. Remove any task definitions first. Titles and other frontmatter remain visible. Unlock the chat before editing or generating, and remember that a generation request sends its selected context to the active provider. See [storage and encryption](storage.md).

Import and export conversations from the File menu. Copy the entire workspace, including `.chatmark/`, for a complete transfer. Portable encrypted exports can preserve encryption, or you can explicitly export a decrypted copy.
