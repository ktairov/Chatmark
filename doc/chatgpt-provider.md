# ChatGPT Plan provider

Documentation reviewed on 2026-10-26, build **0.1.254**. This is a description of shipped code, not a pending integration plan or a guarantee of account eligibility. Future work belongs in the [roadmap](roadmap.md).

## Implemented

- Separate **ChatGPT Plan** connection; **OpenAI API** still uses an API key. No silent fallback between them.
- Browser sign-in, loopback callback, PKCE/state/nonce checks, dynamic registration, signed identity-token validation and separate plan-permission state.
- Account-specific model catalog, server display names/IDs, selected models and explicit **Test** of the preferred model without conversation history.
- Shared Generate/Continue/Compact and scheduled execution, streaming, Stop, terminal partial saves, bounded recovery and native local tools.
- Model-specific Thinking and copied image input. The provider value `xhigh` is labeled **xHigh** in chat and task controls, in both supported UI languages. Availability of a model in the catalog does not prove tools/vision support, remaining quota or success of a later request.
- Final generation speed uses reported output tokens (including hidden reasoning and tool arguments) divided by total model request time, including initial response latency but excluding local tool execution and retry backoff. While streaming, the UI shows a character-based token-rate estimate without a separate approximation marker. If final usage is incomplete, including after stream recovery, the saved rate falls back to visible text/reasoning token estimates divided by model request time. These estimates do not measure hidden output and are display metrics, not billing data.
- Explicit refresh/reconnect/sign-out. Confirmed invalid refresh tokens clear only that account's token set, preserving registration and other accounts; temporary errors retain credentials.

## Setup and verification

Add ChatGPT Plan in Settings → Providers, save settings, reopen it and choose **Continue with ChatGPT**. After signing in, load the catalog, select models, optionally press **Test**, and save. Choose that connection in the chat. Test consumes plan usage and verifies only its particular text request.

Identity, permission to use plan inference, catalog visibility and a successful generation are distinct states. Local mock tests exercise protocols and request construction; they never use a real account or establish service eligibility. Account-side failures remain visible rather than causing browser sign-in or an API-key request automatically.

## Credentials and sessions

OAuth registrations, host/account identity and access/refresh/ID tokens live in `auth.json` beside the application settings file, outside workspaces, exports and browser localStorage. On macOS this is normally `~/Library/Application Support/com.chatmark.desktop/auth.json`. On Windows Go uses Windows ACLs to restrict credential files to the current user, SYSTEM and local administrators. Go rejects credential paths with symlinks or reparse points, files with hard links, and existing files that grant access to other principals. On macOS and Linux the file uses owner-only Unix permissions. These controls restrict filesystem access. The file contents are plaintext.

Atomic replacement and a cross-process lock protect concurrent desktop/task refresh. Symlink/hard-link, owner, size and malformed-file checks reject unsafe credential access. Secret token material is not sent to the WebView or logged. Keychain migration/cleanup code is removed; existing Keychain entries are not touched.

The shared file lock covers short reads and atomic read/modify/write operations only. Browser consent and HTTP calls hold no shared storage lock. Each provider connection has its own cross-process lock for refresh/sign-out/token replacement, so different accounts remain independent and concurrent callers cannot reuse a rotated refresh token. Sign-in snapshots carry a session generation: a delayed browser result cannot overwrite a newer sign-in or restore tokens after sign-out. Existing saved registrations need no migration. Refresh occurs under the provider-specific lock. Confirmed terminal OAuth errors on HTTP 400/401/403 clear tokens but preserve the issued client/host registration and identity. Network failures, 5xx, rate limiting, malformed/unknown errors and `invalid_client` do not erase tokens. Reconnect is offered explicitly; unattended tasks never open a login browser. Sign-out removes local tokens and attempts remote revocation, reporting when remote revocation was not confirmed.

## Transport and local tools

The dedicated Rust transport uses `/v1/responses`, `store:false`, `stream:true`, full required history in `input`, and instructions/developer messages. It does not forward API-key adapter sampling/options or use persistent response IDs. Final success requires completed output and visible text. Tool-only completed turns continue automatically; unfinished calls are never executed.

Local functions use the `chatmark` namespace and the common permissions, 25-call/result budgets, argument validation and Stop handling. Completed output items, encrypted reasoning and corresponding `function_call_output` items are replayed within the current generation. Encrypted reasoning is not persisted as readable message text. Native tool progress and abbreviated arguments/results are shown in the UI.

Temporary stream failures allow at most two continuation retries per provider turn. Partial text stays in the same answer; completed mutations cannot be repeated. Leaked protocol or empty/reasoning-only turns have bounded corrective handling, not unlimited retries. Failed/incomplete streams remain failed, including in tasks. Conversation text/reasoning is saved at completion, Stop or error, not on each chunk; an abrupt process exit can lose the unsaved response. Task progress journals are separate.

The provider timeout limits stream inactivity rather than the total duration of an active response. Function-argument deltas count as generation progress, so a long `create_article` can finish without repeatedly restarting at the old total request timeout. The UI shows **Preparing article…** with a character count while the model builds the call, then **Saving article…** during local execution. These status events are not message text or reasoning, and unfinished arguments are never executed. Keepalive comments do not reset the progress deadline; requests also retain a 30-minute transport cap and Stop support.

## Image input

Copied PNG, JPEG, WebP and GIF attachments are sent as user `input_image` parts containing base64 data URLs and `detail:auto`. The local per-image limit is 10,000,000 decoded bytes. Mixed content preserves text/image order; multiple images and image-only messages work. GIFs must meet the provider's non-animated-image requirements. A vision-capable selected model is required; rejection is not hidden by dropping attachments.

The existing workspace/asset reader decrypts copied images of unlocked encrypted chats in memory; the existing consent for the actual external provider still applies. Files remain encrypted on disk. Multimodal input survives tool rounds, follow-up history and recovery. Empty/malformed base64, oversized images, unsupported binary types and remote binary URLs are rejected without including payloads in errors.

This implementation does not use the Files upload API, hosted image generation, hosted Python or hosted MCP. Other workspace documents, including PDF text, remain available through local [file tools](built-in-tools.md).

## Real-account checks still required

These are verification steps, not missing implementation:

1. Text question and follow-up; Stop, connection interruption and reconnect after an invalid session.
2. Screenshot-only, multiple-image and image-follow-up requests with a vision-capable model; encrypted assets after external-provider consent.
3. Tools on: current date plus a workspace listing; inspect actual tool activity and final text.
4. A scheduled task with the selected model/Thinking/Skills/Tools, **Run now**, launch with GUI closed, Stop and missing-session error.

These requests can consume plan/search usage. Record actual account/model results without exporting secrets or personal chat data. Local tests verify request construction, decryption, limits, native tool execution/recovery and scheduled outcomes, not model understanding of a real picture or every macOS lifecycle event.

## Official references

The implemented protocol was checked during integration; these links are references, not a new availability/pricing audit:

- [Registration and sign-in](https://developers.openai.com/siwc/token-sharing-open-source/sign-in)
- [Models and inference](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference)
- [Route limitations](https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations)
- [Errors and recovery](https://developers.openai.com/siwc/token-sharing-open-source/errors-and-recovery)
- [Image-input format](https://developers.openai.com/api/docs/guides/images-vision?api-mode=responses)

For distribution beyond the current local project, separately recheck current service/product terms. A working local sign-in must not be presented as commercial approval.
