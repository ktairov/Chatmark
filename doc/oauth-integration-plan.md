# План интеграции ChatGPT OAuth

Updated: 2026-10-25. Implemented: OAuth sign-in, account model catalog, explicit connection test, streamed text and image input, local tools, scheduled tasks, model-specific Thinking and terminal refresh-token recovery on macOS. Protocol behavior is covered by mock tests; access for a particular account/model still needs manual verification. Image support does not include generated image output or arbitrary binary file uploads. See the [original research](oauth-research.md) and official documentation linked below. The implementation does not depend on OpenCode tokens or undocumented ChatGPT endpoints.

## Реализовано: первый этап

- Отдельный тип подключения **ChatGPT Plan**, без поля API key, пользовательских заголовков и возможности перенаправить OAuth-токен на другой endpoint.
- Системный браузер, loopback callback на `127.0.0.1` с динамическим портом, PKCE S256, случайные `state` и `nonce`, проверка выданного client ID, подписи ID token по OpenAI JWKS, issuer/audience/expiry/nonce и личности при повторном входе. Неизвестные алгоритмы и подмена аккаунта отвергаются.
- Host ID и отдельные регистрации каждого подключения сохраняются в `auth.json` в папке настроек пользователя. На macOS это `~/Library/Application Support/com.chatmark.desktop/auth.json`. Токены не попадают в `settings.json`, экспорт, workspace или WebView. После ошибки обмена выданный client ID сохраняется без активации непроверенного аккаунта.
- Повторный вход переиспользует client ID и host ID. Вход без разрешения `chatgpt.tokens.use.direct` отображается отдельно от доступа к плану; повторное согласие запрашивается только явным действием пользователя.
- Обновление вращающегося refresh token перед истечением access token, пока экран подключения открыт, перед каждым запросом каталога/генерации и при ручной проверке сессии. `earliest_refresh_at` учитывается. Межпроцессная блокировка сериализует изменение credentials; её пустой файл находится в app data, не в workspace. Stop отменяет ожидание запроса, но не прерывает сохранение уже вращающегося refresh token.
- Выход пытается отозвать refresh token, затем очищает локальные токены, сохраняя регистрацию. Если удалённый отзыв не подтверждён, UI предупреждает. Удаление подключения через UI сначала выполняет выход, даже если затем отменить редактирование настроек.
- Несколько аккаунтов/ChatGPT workspace представлены отдельными подключениями; их идентичности и токены не смешиваются. Файл не зашифрован: на Unix защита основана на правах папки `0700` и файла `0600`. Приложения, работающие от того же пользователя ОС, потенциально могут прочитать его. Это осознанный выбор вместо постоянного использования Keychain, не browser localStorage и не скрытый fallback.
- Наличие OAuth-сессии не считается успешной проверкой inference. Автоматического перехода на API key нет. Каталог моделей и текстовая генерация подключены отдельным Responses-транспортом; существующие API-key адаптеры не изменены.

### Ручная проверка входа

1. Settings → Providers → Add provider → Provider type: **ChatGPT Plan**.
2. Done → Save settings. Снова открыть Settings → Providers и выбрать сохранённое подключение.
3. Нажать **Continue with ChatGPT**, завершить вход и согласие в браузере, вернуться в Chatmark.
4. Проверить Account, Session и Plan permission. Закрыть и повторно открыть настройки: регистрация должна сохраняться. Проверить отмену входа и Sign out.

Автоматические тесты проверяют протокол, криптографическую валидацию, callback, изоляцию данных, блокировки, каталог, поток событий и UI. Они не используют реальные credentials и не доказывают доступность сервиса для конкретного аккаунта.

### Ручная проверка чата

1. После входа нажать **Load catalog** или Refresh models. Выбрать нужные модели; предпочтительная модель используется для проверки подключения.
2. Нажать **Test connection**: это один короткий запрос за счёт лимита плана, без истории разговоров. Успех относится только к этому запросу и выбранной модели.
3. **Save settings**. В обычном чате выбрать модель подключения **ChatGPT Plan**, при необходимости включить Tools и выбрать Thinking из доступных для модели уровней (Auto оставляет значение провайдера).
4. Отправить короткий текст, затем второй вопрос по первому ответу. Проверить потоковый вывод, Stop и сохранение частичного ответа. При ошибке лимита не должно быть платного API-key fallback.

### Текстовая генерация

Используется публичный `POST /v1/responses`, `store:false`, `stream:true`, полный текстовый контекст в `input[]`, `instructions` и роли `developer` вместо явных system-items. Не отправляются неподдерживаемые sampling-параметры, max-output-параметры или previous response ID. Итоговый успех требует `response.completed` и непустого ответа. Промежуточный завершённый ответ может содержать только native function calls. `response.failed`, `response.incomplete` и EOF до завершения сохраняют частичный текст с ошибкой, Stop — с отметкой прерывания. Временные сбои допускают максимум два автоматических повтора с продолжением частичного текста; ошибки разрешений и лимита плана не повторяются. Служебная tool-разметка допускает один корректирующий повтор, но никогда не исполняется.

Desktop Generate/Continue/Compact and scheduled tasks share the transport. Unsupported Thinking modes and binary types fail explicitly before inference. Real-account checks remain necessary for model-specific vision, tools and unattended execution.

### Image input

Copied PNG, JPEG, WebP and GIF attachments (up to 10,000,000 decoded bytes each) are passed as user `input_image` parts with a base64 data URL and `detail:auto`. Mixed messages use an ordered array of `input_text` and `input_image`; text-only history retains its existing wire format. Multiple images and image-only messages are supported. The selected model must accept image input; provider rejection is surfaced rather than dropping the attachment or switching to an API key. GIFs must meet the provider's non-animated-image requirements.

The existing attachment reader applies workspace path checks and decrypts copied assets for unlocked encrypted chats; the existing external-provider consent still applies. Plaintext image bytes exist in memory for inference, not in a new persistent cache. Original multimodal history is replayed through tool rounds and stream recovery. Remote binary URLs, non-user image parts, empty/malformed base64 and other binary types are rejected locally without including their payloads in errors. PDFs and other workspace documents remain accessible through file-reading tools, not direct binary uploads.

This follows the official [plan input limitations](https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations) and [Responses image-input format](https://developers.openai.com/api/docs/guides/images-vision?api-mode=responses); the Files upload API is not used.

Manual check: choose a vision-capable ChatGPT Plan model, paste a screenshot, send a question (also try no text), and then ask a follow-up referring to it. Try multiple images and a tool-assisted question. Check an encrypted conversation after granting external-provider consent. Local tests verify payloads, history/recovery, bounds and decryption; they do not prove a particular account's vision access.

Thinking options use the same conservative, officially documented model registry
for OpenAI API and ChatGPT Plan. Known models expose only their supported levels;
unknown models expose Auto only. Auto omits `reasoning.effort`; Off maps to `none`
only for models that support it. Explicit effort is validated before inference
and preserved across tool rounds and scheduled execution. This registry describes
model capabilities, not account eligibility or remaining usage.

### Local tools and scheduled execution

Local function definitions are sent inside the `chatmark` namespace, with JSON schemas
and `strict:false`. This is client-side tool calling, not hosted web search, hosted
Python, or hosted MCP. Existing workspace permissions, skill/resource access,
memory scope, tool progress, Stop, result-size limits and the 25-call budget apply.
Only finalized native calls from a successfully completed response may execute.
An empty terminal `output` does not erase items already received through
`response.output_item.done`. A reasoning-only or empty completed turn may request
one correction before failing; it is not immediately treated as a transport
failure. Connection verification and the final answer still require actual text.
Corrections never repeat completed mutations, and in-progress items or finalized
arguments alone are never executed as a fallback.
Unknown namespaces, unoffered tools, malformed arguments and duplicate call IDs are
rejected before executing the batch. Protocol text is never interpreted as a call.

Each next request replays completed output items, including encrypted reasoning,
and `function_call_output` items matched by `call_id`, alongside the full original
input. Tool-only responses continue automatically. Exhausting the common budget
requests a final answer with tools removed. Recovery cannot repeat a completed
mutation. Encrypted reasoning is held only for the current generation and is not
saved as readable conversation content. This follows the documented
[plan tool restrictions](https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations)
and [function-calling protocol](https://developers.openai.com/api/docs/guides/function-calling).

Tasks offer configured ChatGPT Plan models, model-specific Thinking, Skills and Tools. The
headless runner locates `auth.json` beside its canonical application settings file,
not in the workspace or runtime cache. Requests read only local credentials and
refresh them under the shared cross-process lock; unattended execution never
attempts legacy Keychain migration or launches a login browser. A missing/expired
session produces a task error with instructions to reconnect in account settings.
Confirmed refresh errors (`invalid_grant`, `invalid_refresh_token`, `token_expired`,
`refresh_token_expired`, `refresh_token_invalidated`, `refresh_token_reused`) on
HTTP 400/401/403 clear only that registration's access/refresh/ID token set under
the existing lock. Identity, issued client ID, host ID and other accounts remain
intact. Plain OAuth error strings and nested error codes are handled; error
descriptions are never logged or displayed. Network failures, 5xx, rate limiting,
unknown errors, malformed responses and `invalid_client` preserve credentials.
The account screen re-reads public session state after failed renewal and offers
Reconnect without automatically launching OAuth. Background runs fail with the
same reconnect guidance; they never start browser sign-in. This follows
[OpenAI's refresh recovery guidance](https://developers.openai.com/siwc/token-sharing-open-source/errors-and-recovery).
Report/monitor modes, clean run context, queuing, partial checkpoints, progress and
Stop use the existing task lifecycle; there is no API-key fallback.

Manual verification: enable Tools and ask for the current date plus a workspace
file listing; verify actual tool rows and the final answer. Then create a one-minute
task with that model and Tools enabled, test Run now and a scheduled launch with
the GUI closed, and inspect its saved result/progress. Finally test Stop and a
missing session. These requests consume plan usage; mock tests do not verify account
eligibility, quota or model-specific tool support.

## Цель и границы

Добавить отдельное подключение **ChatGPT Plan** для входа через браузер и использования разрешённых запросов в рамках подписки пользователя. Существующее подключение **OpenAI API** с API-ключом сохранить без изменений. Вход не импортирует разговоры ChatGPT и не гарантирует доступ к каждой модели или безлимитную генерацию. Доступность проверяется для конкретного аккаунта, модели и запроса.

Официальный сценарий доступен для open-source инструментов и личных проектов, работающих локально. **Предварительно запрашивать или регистрировать client ID для этого сценария не нужно:** при первом входе используется `client_id=dynamic_agent_client`, а OpenAI выдаёт отдельный `client_id` после согласия пользователя. Его нужно сохранить для последующих входов в тот же аккаунт/workspace. Для платного или удалённо размещённого продукта предусмотрен отдельный запрос доступа; не считать локальный сценарий разрешением на такую дистрибуцию. [Регистрация и вход](https://developers.openai.com/siwc/token-sharing-open-source/sign-in), [доступность локального сценария](https://developers.openai.com/cookbook/articles/sign-in-with-chatgpt), [запрос для коммерческих партнёров](https://developers.openai.com/siwc/request-client-id).

## Как подтверждать доступ

Не объединять «вошёл в ChatGPT», «разрешил использовать план», «модель есть в каталоге» и «запрос успешно выполнен» в одно состояние:

1. **Личность.** Проверенный ID token подтверждает аккаунт, но не разрешает inference. Отказ в согласии или отсутствие `chatgpt.tokens.use.direct` оставляет подключение в состоянии «вход выполнен, использование плана выключено». Не начинать генерацию и не переключаться автоматически на API key. [Разрешения](https://developers.openai.com/siwc/token-sharing-open-source/sign-in), [восстановление согласия](https://developers.openai.com/siwc/token-sharing-open-source/errors-and-recovery).
2. **Каталог.** `/v1/models` показывает модели выбранного аккаунта, но запись в списке не является проверкой права на конкретную операцию. Обновлять список при смене аккаунта; не помечать модель как гарантированно доступную только по наличию в каталоге. [Модели и inference](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference).
3. **Пробный запрос.** После согласия и выбора модели предложить явное действие `Test connection`: короткий запрос тем же маршрутом `POST /v1/responses`, который будет использовать Chatmark (`store: false`, `stream: true`). Не расходовать лимит незаметно при открытии настроек или обновлении каталога. Успех фиксировать только после `response.completed`; `response.failed`, `response.incomplete` и обрыв потока — не успех. Проверка подтверждает доступ этой модели и запроса **в данный момент**, но не обещает постоянный доступ или отсутствие лимитов. [Модели и inference](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference).
4. **Ошибки после входа.** Различать отсутствие права (`subscription_sharing_user_not_eligible`, 403), исчерпанный лимит приложения/плана (`subscription_sharing_usage_limit_exceeded`, 429), временную недоступность проверки лимита (`subscription_sharing_usage_unavailable`, 503) и неподдерживаемую возможность (`subscription_sharing_unsupported_capability`, 400). Сохранять HTTP status, код, параметр и request ID для диагностики; 403 eligibility не исправлять бесконечным повтором OAuth. [Ошибки и восстановление](https://developers.openai.com/siwc/token-sharing-open-source/errors-and-recovery).

## Точки интеграции в текущем коде

- `src/src-tauri/src/settings.rs`: сейчас подключение содержит `api_key`; OAuth-профиль и секреты нельзя представлять как ещё один API-ключ. Публичное представление настроек должно передавать в UI только состояние подключения и сведения об аккаунте.
- `src/src-tauri/src/providers.rs`: текущий OpenAI-путь использует `genai` с `AdapterKind::OpenAI`, а поток обрабатывает текст, reasoning и usage. Для подписки нужен Responses API и отдельная проверка допустимого тела запроса и конечных событий.
- `src/src/ProviderSettings.tsx`, `src/src/model.ts`, `src/src/api.ts`: добавить подключение, выбор аккаунта, состояние согласия, модельный каталог и команды авторизации/выхода. Ключевой способ не заменять.
- `src/src-tauri/src/conversations.rs`: история, system prompt, изображения и Compact должны преобразовываться в формат, разрешённый маршрутом ChatGPT Plan, без изменения существующих файлов только ради OAuth.

## Этапы

1. **Контракт и безопасность.** Ввести отдельный тип подключения либо явный `auth_method`, не допускающий смешивания API key и OAuth. Выбрать постоянный идентификатор установки `ext_agent_host_id`. Определить защищённое локальное хранилище токенов вне workspace, экспорта настроек, логов и WebView. Зафиксировать модель нескольких регистраций/аккаунтов и то, что происходит при удалении подключения.
2. **Вход.** Реализовать системный браузер и loopback callback на `127.0.0.1`, PKCE, `state`, `nonce`, динамическую регистрацию с `client_id=dynamic_agent_client`, сохранение выданного client ID, обмен кода и проверку подписи/claims ID-токена. Отдельно проверять выданный scope `chatgpt.tokens.use.direct`; успешный вход без него не разрешает генерацию. [Протокол регистрации](https://developers.openai.com/siwc/token-sharing-open-source/sign-in).
3. **Жизненный цикл сессии.** Обновлять access token перед истечением срока, сериализовать refresh для одного аккаунта и атомарно сохранять заменённый refresh token. Предусмотреть повторный вход, смену аккаунта, выход с попыткой отзыва токена и явную ошибку при недоступной подписке. Не переключать генерацию молча на платный API key. [Аккаунты и сессии](https://developers.openai.com/siwc/token-sharing-open-source/profiles-and-sessions), [ошибки и восстановление](https://developers.openai.com/siwc/token-sharing-open-source/errors-and-recovery).
4. **Каталог моделей.** Запрашивать `/v1/models` с OAuth access token выбранного аккаунта. Для списка брать модели с `visibility: "list"`, показывать `display_name`, а в запрос отправлять `slug`. Обновлять каталог при смене аккаунта; наличие модели в списке не считать доказательством права на конкретную генерацию. [Модели и inference](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference).
5. **Минимальная генерация и проверка доступа.** Проверить `genai` `OpenAIResp` на реальном разрешённом запросе; если он добавляет недопустимые поля или не даёт корректно различить terminal events, сделать узкий отдельный Responses-адаптер. Отправлять полный нужный контекст в `input`, `store: false`, `stream: true`; system prompt передавать как `instructions`/developer message, а не как system item. Добавить короткий пробный запрос через тот же адаптер по явному действию пользователя. Успех — только `response.completed`; `response.failed`, `response.incomplete`, обрыв и Stop обрабатывать раздельно. Пробный запрос не должен отправлять существующий разговор пользователя. [Формат и ограничения](https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations), [проверка запроса](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference).
6. **Подключение сценариев Chatmark.** Сначала Generate, затем Continue и Compact через общий жизненный цикл операции. Сохранить streaming, partial-ответ, скорость, ошибки и актуальность workspace/chat при завершении. Для вложений отдельно проверить разрешённые типы и возможности выбранной модели; не обещать поддержку всех файлов.
7. **Интерфейс.** В Providers показывать `Continue with ChatGPT`, активный аккаунт, отдельный статус разрешения на использование плана, результат последней проверки модели, Reconnect/Sign out и ссылку Manage usage. Не писать просто «доступно» на основании входа или каталога. При ошибке лимита предлагать Manage usage; при отсутствии scope — повторное согласие; при eligibility 403 — объяснение без автоматических повторов. В меню модели ясно отделить ChatGPT Plan от OpenAI API. Для зашифрованного разговора применять существующее согласие на отправку контекста внешнему провайдеру. [Ошибки](https://developers.openai.com/siwc/token-sharing-open-source/errors-and-recovery), [рекомендации для UI](https://developers.openai.com/siwc/ui-ux-guidelines).

## Проверки готовности

- Вход, отказ в согласии и успешный вход без `chatgpt.tokens.use.direct`, неправильный `state`/`nonce`, неверный или чужой client ID, недоступный callback, смена аккаунта и повторный вход после перезапуска. При отсутствии scope генерация заблокирована, API key не подставляется молча.
- Одновременные запросы при истекающем токене приводят к одному refresh; выход очищает локальные секреты; экспорт настроек и логи не содержат токенов.
- Каталог моделей соответствует выбранному аккаунту; запрос использует `slug`; модель из каталога может быть отклонена, и UI показывает фактическую ошибку без ложного статуса «доступно».
- Пробный запрос с нейтральным текстом подтверждает `response.completed` для выбранной модели; 403 eligibility, 429 usage limit, 503 usage unavailable, 400 unsupported capability и отсутствие terminal event обработаны раздельно.
- Generate/Continue/Compact завершаются корректно при `response.completed`, `response.failed`, `response.incomplete`, обрыве и Stop; сохранённый разговор остаётся читаемым.
- Проверен реальный end-to-end сценарий на подходящем Plus/Pro аккаунте. Мок-тесты и наличие модели в каталоге не подтверждают право аккаунта на использование подписки; успешный запрос не гарантирует доступ в будущем.

## Решение по хранению

Используется отдельный `auth.json` в `app_config_dir()` Tauri, рядом с `settings.json`, но не внутри него. Access/refresh/ID tokens, host ID и регистрации сохраняются атомарно через временный файл, fsync и rename, под общей межпроцессной блокировкой. Чтение не следует симлинкам; hard links, чужой владелец, повреждённый JSON и слишком большой файл отклоняются без перезаписи. Экспорт настроек и workspace этот файл не включают. Секреты не передаются в WebView и не пишутся в логи. Защита Unix-права, а не шифрование; Windows ACL отдельно не реализованы. Перед коммерческой дистрибуцией отдельно проверить продуктовые условия.

### File-only credential storage

The temporary Keychain migration backend has been removed. Account settings,
sign-in, refresh, sign-out, inference and scheduled tasks all use `auth.json` only;
none reads, writes or deletes OAuth Keychain entries. Existing file-based sessions
and host identity remain unchanged. Obsolete migration fields in an existing file
are ignored and disappear on its next normal save; no startup conversion is needed.
Old Keychain entries are left untouched. An installation that still has credentials
only in Keychain must sign in again. `Retry session check` retries a failed file
read without clearing credentials or registering a new client. The build guard
still requires closing the running app before overwriting its bundle.
# Model catalog and connection verification (2026-10-23)

The ChatGPT Plan provider can fetch the signed-in account's current model catalog,
preserving server order and using `display_name` for labels and `slug` for requests.
Hidden models and manual model IDs are not offered. Selected models and their names
are saved in ordinary provider settings; OAuth credentials remain in the separate auth.json file.

`Test connection` makes one explicit, short Responses request with the preferred
selected model. It consumes plan usage, sends no conversation history, and only
reports success after `response.completed` and nonempty text. Signing in or loading
the catalog alone never claims verified inference or remaining quota. Admission,
scope, usage-limit, incomplete-response and interrupted-stream failures are shown
without an API-key fallback. Tests use local mock servers, not real accounts.

