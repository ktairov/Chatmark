<img src="src/branding/icon.png" alt="" width="96" align="right">

# Chatmark

Chatmark is a native desktop app for working with language models. It saves each conversation as a Markdown file in your workspace, so you can keep a local archive, edit past messages, and branch a discussion without losing its context.

## What you can do

- **Branch a conversation** at any message or clone the full chat. A new branch takes its title from your first new message unless you name it yourself.
- **Search and organize chats** with folders, tags, pins, and an archive. Link directly to a conversation or an individual message.
- **Choose a model per chat.** Adjust Thinking where the model supports it, stop a streaming reply, continue it, or regenerate an answer.
- **Work with Markdown and files.** Render code, tables, and math, attach files, and save an answer as a separate Markdown article.
- **Give models workspace tools** for files, Python, memory, web research, and reusable skills. Schedule reports or recurring tasks on macOS.
- **Encrypt individual conversations** and copied attachments with a password.

## Get started on macOS

Build from the repository root with Go 1.27.3 or later and the Xcode tools.

```sh
make -C src native-build
open "src/build/native/darwin-$(go env GOARCH)/Chatmark.app"
```

1. Open or create a workspace folder.
2. In **Settings → Providers**, add a connection and enable the models you want to use.
3. Open a new conversation, choose a model, and send a message.

Connect to Ollama for local inference or to OpenRouter, OpenAI, Anthropic, Gemini, and OpenAI-compatible endpoints. **ChatGPT Plan** uses browser sign-in and reads Thinking levels from the model catalog for your account. **Google Antigravity** uses your configured ACP CLI for interactive chats. [Provider setup](doc/user-guide.md#choose-a-provider) · [ChatGPT Plan](doc/chatgpt-provider.md)

## Workspace data

Active conversations are Markdown files. The workspace’s hidden `.chatmark/` directory holds archives, copied attachments, skills, memory, and task state. Copy the entire workspace for a backup or transfer. Provider credentials and window state live outside the workspace. Model requests send the selected context to the configured provider, and titles and other conversation metadata remain readable when the body is encrypted. [Storage and encryption](doc/storage.md)

## Development

Chatmark is written in Go with a native MyGo interface.

| Command | Result |
| --- | --- |
| `make -C src native-dev` | Run from source. Add `WORKSPACE=/path/to/workspace` to open a specific workspace. |
| `make -C src native-test` | Run the test suite, Go vet, and the race detector. |
| `make -C src native-build` | Build a `Chatmark.app` bundle for the host architecture. |
| `make -C src native-package` | Build a universal macOS app and disk image. |

Set `CHATMARK_CONFIG_DIR` to a separate directory for an isolated test configuration. Build and packaging commands reserve the next patch version in `src/mygo.json`. Set a local signing identity with `git config --local chatmark.signingIdentity`, or pass `-sign` to `go run ./tools/buildapp` from `src/`.

## Documentation

- [User guide](doc/user-guide.md)
- [Built-in tools](doc/built-in-tools.md), [workspace skills](doc/skills.md), and [memory](doc/memory-tools.md)
- [Scheduled tasks](doc/scheduled-tasks.md)
- [Architecture](doc/architecture.md) and [testing](doc/testing.md)
