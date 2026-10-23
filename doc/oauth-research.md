# ChatGPT OAuth в Chatmark: исследование

Обновлено: 2026-10-23. На macOS реализованы OAuth-вход, управление сессией, каталог моделей аккаунта, явный тест подключения, потоковая текстовая генерация, локальные Tools и scheduled tasks. Бинарные вложения пока не поддерживаются. Tools и фоновые задачи проверены мок-тестами; доступность для конкретного аккаунта требует ручной проверки. Подробности — в [плане интеграции](oauth-integration-plan.md).

## Вывод

Официальный путь существует: [Sign in with ChatGPT](https://developers.openai.com/siwc/quickstart) допускает open-source инструменты и личные локальные проекты к ChatGPT plan usage через OAuth без пользовательского API-ключа, если учётная запись и запрос соответствуют требованиям. Для такого клиента не нужен предварительный client ID: первое подключение динамически регистрируется с `client_id=dynamic_agent_client`, затем OpenAI возвращает выданный ID для сохранения и повторного входа. Для платного или удалённо размещённого продукта предусмотрен отдельный запрос доступа. [Регистрация](https://developers.openai.com/siwc/token-sharing-open-source/sign-in), [доступность](https://developers.openai.com/cookbook/articles/sign-in-with-chatgpt).

Это не доступ к обычному ChatGPT веб-интерфейсу, не импорт разговоров и не произвольный bearer-токен. Identity-scopes сами по себе не дают права на inference: нужны отдельные Responses API scopes и согласие пользователя. [Источник](https://developers.openai.com/siwc/quickstart).

## Почему доступ нельзя обещать до реального запроса

- Успешный вход подтверждает личность. Для генерации дополнительно требуется фактически выданный scope `chatgpt.tokens.use.direct`; пользователь может отклонить это разрешение. В таком случае показать «подключено, использование плана выключено», а не «готово к генерации». [Вход](https://developers.openai.com/siwc/token-sharing-open-source/sign-in), [ошибки](https://developers.openai.com/siwc/token-sharing-open-source/errors-and-recovery).
- Каталог `/v1/models` привязан к выбранному аккаунту, но сам по себе не подтверждает право на конкретную модель или операцию. По явному действию пользователя нужен короткий пробный запрос через `POST /v1/responses` с `store: false` и `stream: true`; успех — только `response.completed`. Проверка расходует доступный лимит и относится к выбранной модели и моменту времени. [Модели и inference](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference).
- Даже после входа возможны 403 `subscription_sharing_user_not_eligible` из-за пользователя/workspace/политики, 429 `subscription_sharing_usage_limit_exceeded`, 503 `subscription_sharing_usage_unavailable` и 400 `subscription_sharing_unsupported_capability`. Не повторять OAuth циклом для eligibility-ошибки и не переключаться незаметно на платный API key. [Ошибки и восстановление](https://developers.openai.com/siwc/token-sharing-open-source/errors-and-recovery).

## Что потребуется

1. Новая схема авторизации подключения OpenAI: `API key` или `Continue with ChatGPT`, с отдельным OAuth account ID, expiry и состоянием сессии. Не хранить refresh token как `api_key` в экспортируемых настройках. Выбран отдельный локальный `auth.json` с Unix-правами `0600`, атомарной записью и блокировкой: вне workspace, экспорта и логов. Файл не зашифрован и доступен приложениям того же пользователя ОС. Первоначальный Keychain backend оставлен только для однократного переноса старых регистраций.
2. Реализовать официальный desktop browser flow: динамическая регистрация клиента, PKCE, callback, проверка `state`, обмен code, refresh и отзыв доступа. Подробности — [open-source flow](https://developers.openai.com/siwc/token-sharing-open-source) и [token reference](https://developers.openai.com/siwc/token-sharing-open-source/token-reference). Access token действует час; refresh token меняется при каждом обновлении и рассчитан на 30 дней.
3. Отдельное получение моделей для OAuth-учётной записи: официальный endpoint `/v1/models` возвращает каталог в `models[]`, а не привычный API-key каталог `data[]`; показывать модели с допустимой видимостью. [Источник](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference).
4. Отдельный путь генерации через Responses API с `store: false`, `stream: true`, обработкой событий и проверкой `response.completed`. Текущий `genai`-адаптер для API key нельзя считать совместимым без проверки формата, режимов reasoning, ошибок и лимитов. [Источник](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference).
5. Тесты callback/refresh/отзыва, ошибки недоступного плана, смены учётной записи, каталогов и stream; отдельное согласие на отправку данных во внешний сервис.

Рекомендация: сначала оставить действующий API-key способ без изменений, затем добавить ChatGPT как **отдельный тип авторизации OpenAI**, а не вставлять скопированный OAuth token в поле ключа. Не использовать недокументированные endpoints или извлечение токенов другого приложения.
