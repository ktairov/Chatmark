# Chatmark

Chatmark is a local desktop app for long-running conversations with language models. It stores conversations as Markdown and supports branches, full clones, message editing, attachments, and per-conversation encryption. The app is written in Go with a native MyGo interface.

## Get started

1. Open or create a workspace.
2. In **Settings → Providers**, add a connection and select its models. You can set a default model for new conversations.
3. Create a conversation, choose a model, and send your first message.

Chatmark supports Ollama, OpenRouter, OpenAI, Anthropic, Gemini, and OpenAI-compatible endpoints. [ChatGPT Plan](doc/chatgpt-provider.md) uses browser sign-in. [Antigravity](doc/user-guide.md#choose-a-provider) connects through ACP for interactive chats and uses the account and model configured in the official CLI.

## Features

- Organize conversations in workspaces and folders with tags, pins, search, archive, and system Trash.
- Stream replies with Thinking, Stop, Continue, and Regenerate. Branch from a message or clone a full conversation before experimenting.
- Render Markdown tables, math, code, and [conversation links](doc/conversation-links.md). Save an article as a separate document and export plain Markdown.
- Use [workspace skills](doc/skills.md), [built-in tools](doc/built-in-tools.md), and [explicit memory](doc/memory-tools.md). The bundled Compact skill creates a handoff for a new conversation.
- Schedule reports and monitoring runs through [Scheduled Tasks](doc/scheduled-tasks.md). On macOS, the background scheduler can run while the app window is closed.
- Configure appearance, keyboard shortcuts, the interface language, and the size of the sidebar and composer.

## Build and test

Use Go 1.27.3 or later and the Xcode tools for macOS builds. Run these commands from the repository root:

```sh
make -C src native-dev
make -C src native-test
make -C src native-build
```

Pass `WORKSPACE=/path/to/workspace` to `native-dev` to open a specific workspace. Set `CHATMARK_CONFIG_DIR` to a separate directory for an isolated test configuration.

`native-build` produces `src/build/native/darwin-<arch>/Chatmark.app`. `native-package` produces a universal macOS app and DMG. Each packaging run reserves the next patch version in `src/mygo.json`. Set the local signing identity with `git config --local chatmark.signingIdentity`, or pass `-sign` to `go run ./tools/buildapp` from `src/`.

## Data and documentation

Active conversations live in the workspace as Markdown files. The hidden `.chatmark/` directory holds archived chats, attachments, skills, memory, and temporary task state. Copy the entire workspace to back it up or move it to another machine. Provider credentials and native window state are stored separately.

[User guide](doc/user-guide.md) · [Storage and encryption](doc/storage.md) · [Architecture](doc/architecture.md) · [Testing](doc/testing.md)
