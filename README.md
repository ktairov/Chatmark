# Chatmark

Chatmark is a local-first desktop client for long-running conversations with language models. Conversations are portable Markdown files; attachments live beside them, and individual chats can be encrypted with their own passwords.

## Development

The Tauri/React application lives in `src/`.

```sh
cd src
npm install
npm run tauri:dev
```

Run the complete local verification suite:

```sh
cd src
npm test -- --run
npm run build
cd src-tauri
cargo test
cargo clippy --all-targets -- -D warnings
```

Build the macOS application bundle:

```sh
cd src
npm run tauri:build:app
```

The bundle is written to `src/src-tauri/target/release/bundle/macos/Chatmark.app`. The build script atomically advances the internal build counter only after a successful build.

## Local data and security

The selected workspace contains `chats/`, `archive/`, and `assets/`; it can be synchronized using the user's own Git repository. Provider keys are stored separately in the platform configuration directory and are excluded from settings exports. Encrypted chats use Argon2id and XChaCha20-Poly1305. Passwords are never persisted.

See [the project specification](doc/chatmark_spec.md) for the storage format and product behavior.
