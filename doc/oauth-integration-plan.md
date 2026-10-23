# План интеграции ChatGPT OAuth

Обновлено: 2026-10-23. Реализованы OAuth-вход, каталог моделей аккаунта, явная проверка подключения и потоковый текстовый чат на macOS. Реальный запрос конкретного аккаунта требует ручной проверки. Tools, бинарные вложения и scheduled tasks для ChatGPT Plan пока не включены. Основа: [предыдущее исследование](oauth-research.md) и официальная документация OpenAI, указанная ниже. Реализация не зависит от токенов OpenCode или недокументированных endpoints ChatGPT.

## Реализовано: первый этап

- Отдельный тип подключения **ChatGPT Plan**, без поля API key, пользовательских заголовков и возможности перенаправить OAuth-токен на другой endpoint.
- Системный браузер, loopback callback на `127.0.0.1` с динамическим портом, PKCE S256, случайные `state` и `nonce`, проверка выданного client ID, подписи ID token по OpenAI JWKS, issuer/audience/expiry/nonce и личности при повторном входе. Неизвестные алгоритмы и подмена аккаунта отвергаются.
- Host ID и отдельные регистрации каждого подключения сохраняются в macOS Keychain под сервисом `com.chatmark.desktop.chatgpt-oauth`. Токены не попадают в настройки, экспорт, workspace или WebView. После ошибки обмена выданный client ID сохраняется без активации непроверенного аккаунта.
- Повторный вход переиспользует client ID и host ID. Вход без разрешения `chatgpt.tokens.use.direct` отображается отдельно от доступа к плану; повторное согласие запрашивается только явным действием пользователя.
- Обновление вращающегося refresh token перед истечением access token, пока экран подключения открыт, перед каждым запросом каталога/генерации и при ручной проверке сессии. `earliest_refresh_at` учитывается. Межпроцессная блокировка сериализует изменение credentials; её пустой файл находится в app data, не в workspace. Stop отменяет ожидание запроса, но не прерывает сохранение уже вращающегося refresh token.
- Выход пытается отозвать refresh token, затем очищает локальные токены, сохраняя регистрацию. Если удалённый отзыв не подтверждён, UI предупреждает. Удаление подключения через UI сначала выполняет выход, даже если затем отменить редактирование настроек.
- Несколько аккаунтов/ChatGPT workspace представлены отдельными подключениями; их идентичности и токены не смешиваются. Пока защищённое хранилище поддерживается только на macOS, без небезопасного fallback в plaintext.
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
3. **Save settings**. В обычном чате выбрать модель подключения **ChatGPT Plan**, выключить Tools и оставить Thinking: Auto.
4. Отправить короткий текст, затем второй вопрос по первому ответу. Проверить потоковый вывод, Stop и сохранение частичного ответа. При ошибке лимита не должно быть платного API-key fallback.

### Текстовая генерация

Используется публичный `POST /v1/responses`, `store:false`, `stream:true`, полный текстовый контекст в `input[]`, `instructions` и роли `developer` вместо явных system-items. Не отправляются неподдерживаемые sampling-параметры, max-output-параметры, инструменты или previous response ID. Успех требует `response.completed` и непустого ответа. `response.failed`, `response.incomplete` и EOF до завершения сохраняют частичный текст с ошибкой, Stop — с отметкой прерывания. Временные сбои допускают максимум два автоматических повтора с продолжением частичного текста; ошибки разрешений и лимита плана не повторяются. Служебная tool-разметка допускает один корректирующий повтор, но никогда не исполняется.

Существующие desktop Continue/Compact используют общий текстовый транспорт, но отдельная проверка реальным аккаунтом ещё нужна. Для Tools, бинарных вложений, дополнительных режимов Thinking и фонового CLI пока возвращается явная ошибка до отправки запроса.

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

Для первого этапа выбрано macOS Keychain: настройки подключения остаются в конфиге, access/refresh/ID tokens и регистрация — в защищённом хранилище ОС, а не в Markdown workspace. Для других ОС ещё нужен отдельный защищённый backend без plaintext fallback. Перед не-open-source или коммерческой дистрибуцией отдельно проверить продуктовые условия.

### Keychain and development rebuilds

Quit Chatmark before rebuilding its bundle, then reopen the new build. The build
script refuses to overwrite a currently running build executable. macOS Keychain
uses application identity to authorize access; ad-hoc development builds can
change that identity on each rebuild. A new build may require approving a new
Keychain prompt. Stable access across releases requires a stable signing identity;
the build guard does not replace proper signing.

Keychain read failures display their OSStatus and leave the session unknown, not
signed out. `Retry Keychain access` retries the read without registering a new OAuth
client, clearing selected models or replacing credentials. Unlock the login
keychain and approve access for the current Chatmark build when prompted. Never
disable item access controls or delete credentials just to suppress this error.
# Model catalog and connection verification (2026-10-23)

The ChatGPT Plan provider can fetch the signed-in account's current model catalog,
preserving server order and using `display_name` for labels and `slug` for requests.
Hidden models and manual model IDs are not offered. Selected models and their names
are saved in ordinary provider settings; OAuth credentials remain in Keychain.

`Test connection` makes one explicit, short Responses request with the preferred
selected model. It consumes plan usage, sends no conversation history, and only
reports success after `response.completed` and nonempty text. Signing in or loading
the catalog alone never claims verified inference or remaining quota. Admission,
scope, usage-limit, incomplete-response and interrupted-stream failures are shown
without an API-key fallback. Tests use local mock servers, not real accounts.

