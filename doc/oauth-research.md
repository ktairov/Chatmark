# ChatGPT OAuth в Chatmark: исследование

Дата: 2026-10-01. Статус: исследовано, **не реализовано**.

## Вывод

Официальный путь существует: [Sign in with ChatGPT](https://developers.openai.com/siwc/quickstart) разрешает open-source клиентам использовать ChatGPT plan usage через OAuth без пользовательского API-ключа, если учётная запись и запрос соответствуют требованиям. В [OpenCode](https://opencode.ai/docs/providers) пользователю предлагается выбор между входом ChatGPT Plus/Pro в браузере и ручным API key. Это разные способы авторизации и их нельзя сводить к одному полю «ключ».

Это не доступ к обычному ChatGPT веб-интерфейсу, не импорт разговоров и не произвольный bearer-токен. Identity-scopes сами по себе не дают права на inference: нужны отдельные Responses API scopes и согласие пользователя. [Источник](https://developers.openai.com/siwc/quickstart).

## Что потребуется

1. Новая схема авторизации подключения OpenAI: `API key` или `Continue with ChatGPT`, с отдельным OAuth account ID, expiry и состоянием сессии. Не хранить refresh token как `api_key` в экспортируемых настройках; использовать защищённое хранилище ОС и исключать секреты из backup/логов.
2. Реализовать официальный desktop browser flow: динамическая регистрация клиента, PKCE, callback, проверка `state`, обмен code, refresh и отзыв доступа. Подробности — [open-source flow](https://developers.openai.com/siwc/token-sharing-open-source) и [token reference](https://developers.openai.com/siwc/token-sharing-open-source/token-reference). Access token действует час; refresh token меняется при каждом обновлении и рассчитан на 30 дней.
3. Отдельное получение моделей для OAuth-учётной записи: официальный endpoint `/v1/models` возвращает каталог в `models[]`, а не привычный API-key каталог `data[]`; показывать модели с допустимой видимостью. [Источник](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference).
4. Отдельный путь генерации через Responses API с `store: false`, `stream: true`, обработкой событий и проверкой `response.completed`. Текущий `genai`-адаптер для API key нельзя считать совместимым без проверки формата, режимов reasoning, ошибок и лимитов. [Источник](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference).
5. Тесты callback/refresh/отзыва, ошибки недоступного плана, смены учётной записи, каталогов и stream; отдельное согласие на отправку данных во внешний сервис.

Рекомендация: сначала оставить действующий API-key способ без изменений, затем добавить ChatGPT как **отдельный тип авторизации OpenAI**, а не вставлять скопированный OAuth token в поле ключа. Не использовать недокументированные endpoints или извлечение токенов другого приложения.
