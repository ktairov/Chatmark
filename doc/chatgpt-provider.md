# ChatGPT Plan provider

ChatGPT Plan is a separate provider type with browser sign-in. It sends supported requests through the signed-in account's authorized ChatGPT Plan connection.

## Connect an account

1. Open **Settings → Providers**, add **ChatGPT Plan**, and save settings.
2. Reopen the provider and choose **Continue with ChatGPT**. Complete the browser flow.
3. Refresh the model catalog and select the models to make available in chats or scheduled tasks.

The settings panel shows whether the account is signed in, expired, or missing plan authorization. Reconnect in the app if the session needs attention. **Sign out** removes the local session and attempts remote revocation.

## Credentials and sessions

`auth.json` lives beside `settings.json`, outside the workspace. It stores registration and session credentials separately for each provider connection and is excluded from settings export. The file is plaintext and is protected by filesystem access controls. On Unix it uses owner-only permissions; Windows uses restricted ACLs.

Cross-process locks and atomic writes allow the desktop app and task workers to share sessions. Credential refresh is serialized per connection, and unattended tasks do not open a browser to sign in.

## Requests and tools

The Go adapter uses streamed Responses requests with `store: false`, the selected model, and the required conversation context. It supports text, copied image input for eligible models, and [Chatmark tools](built-in-tools.md). The Thinking menu uses the signed-in account's catalog to show the selected model's supported standard reasoning levels. **Auto** leaves the effort to the provider and remains available when the catalog provides no usable levels.

Completed tool calls and their results are handled within the turn. Temporary stream interruptions can use bounded recovery, and completed changes are protected against replay. Stop cancels the request. The inactivity limit tracks meaningful progress, including streamed tool-call arguments.

The adapter sends copied images as image parts. It can read images from an unlocked protected conversation for a request using the normal external-provider consent flow. Local file tools are available for text and PDF retrieval where the selected model supports tools.

[Account sign-in reference](https://developers.openai.com/siwc/token-sharing-open-source/sign-in) · [Models and inference reference](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference)
