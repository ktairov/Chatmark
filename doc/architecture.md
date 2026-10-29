# Архитектура и разработка

Карта модулей и жизненный цикл актуализированы 2026-10-27 для сборки 0.1.261. Следующие работы находятся в едином [roadmap](roadmap.md). Расписания и консольный запуск описаны в [Scheduled tasks](scheduled-tasks.md).

## Границы приложения

React/TypeScript управляет экраном и вызывает Tauri-команды. Rust хранит файлы, настройки и ключи, выполняет шифрование и сетевые запросы. Для обычных API-провайдеров используется `genai`, для ChatGPT Plan — отдельный Rust Responses/SSE-транспорт; собственного HTTP/SSE-парсера генерации в интерфейсе нет. Получение списка моделей реализовано отдельно через `reqwest`.

```text
React: App → Sidebar / ConversationView / Composer, Markdown, оформление
                 │ invoke / events
Rust: Tauri commands → conversations + format / settings / crypto / providers + catalog
                 │
Markdown workspace, settings.json, API провайдеров
```

Scheduled tasks обнаруживаются сканированием поля `tasks` в метаданных бесед. `tasks/repository.rs` сохраняет определения и скрытые записи запусков в Markdown; `tasks/runtime.rs` обслуживает временный прогресс и управление выполнением в `.chatmark/tasks/`. Отдельных файлов определений и постоянных JSON-журналов нет, миграция прежних задач не выполняется.

## Карта исходников

| Файл | Ответственность сейчас |
| --- | --- |
| [App.tsx](../src/src/App.tsx) | Координация экранов, состояние беседы и обработчики действий; ещё не тонкий контейнер |
| [workspaceActions.ts](../src/src/workspaceActions.ts) | Загрузка снимка workspace при переключении/создании и откат backend при ошибке загрузки |
| [conversationActions.ts](../src/src/conversationActions.ts) | Однократное сохранение черновика при параллельных вызовах; добавление сообщения и изображений с проверкой актуальности |
| [generationActions.ts](../src/src/generationActions.ts) | Контроллер Send, Continue, Compact, Stop, приём результата/partial и блокировка завершённых зашифрованных фоновых чатов |
| [useConversationEdits.ts](../src/src/hooks/useConversationEdits.ts) | Состояние редактирования и Undo, удаление/восстановление сообщений и выбор контекста |
| [AppDialogs.tsx](../src/src/AppDialogs.tsx), [SettingsDialog.tsx](../src/src/SettingsDialog.tsx) | Диалоги папок, workspace, шифрования и экран настроек; состояние форм локально для диалогов |
| [Sidebar.tsx](../src/src/Sidebar.tsx), [SidebarTree.tsx](../src/src/SidebarTree.tsx) | Sidebar, дерево бесед и папок, pinned, теги, выбор workspace и DnD-представление |
| [ConversationView.tsx](../src/src/ConversationView.tsx), [ConversationMessage.tsx](../src/src/ConversationMessage.tsx) | System prompt, список и карточка сообщений, inline edit, отображение streaming/Compact |
| [Composer.tsx](../src/src/Composer.tsx) | Поле ввода, вложения, выбор модели/Thinking, кнопки отправки и Compact |
| [api.ts](../src/src/api.ts) | Типизированные обёртки Tauri invoke/listen и системных диалогов |
| [ScheduledTasks.tsx](../src/src/ScheduledTasks.tsx) | Плоский список Tasks, действия задачи и диалог календарного расписания |
| [tasks.rs](../src/src-tauri/src/tasks.rs) | Координация задач, headless runner и CLI; общий минутный launchd dispatcher — в tasks/scheduler.rs; определения/история — в Markdown, runtime — в .chatmark/tasks/ |
| [execution.rs](../src/src-tauri/src/execution.rs) | Общий контекст streaming/tools для Tauri и фонового процесса без окна |
| [model.ts](../src/src/model.ts) | TypeScript-модель, дерево веток, видимые сообщения, редактирование и оценки контекста |
| [MarkdownContent.tsx](../src/src/MarkdownContent.tsx) | Общий Markdown-рендерер с GFM, remark-math и KaTeX; безопасный перенос `<br>` в ячейках таблиц |
| [codeHighlight.ts](../src/src/codeHighlight.ts), [code-highlight.css](../src/src/code-highlight.css) | Подсветка явно помеченных блоков через rehype-highlight/Highlight.js; цвета синтаксиса из светлой/тёмной палитры |
| [useConversationSearch.ts](../src/src/hooks/useConversationSearch.ts) | Debounce поиска и игнорирование результатов устаревшего запроса/workspace |
| [useGenerationOperation.ts](../src/src/hooks/useGenerationOperation.ts) | Идентичность операции, streaming-снимок, отмена и фильтрация поздних chunk по workspace/chat |
| [providerModels.ts](../src/src/services/providerModels.ts) | Слияние фонового каталога моделей без замены остальных настроек |
| [ProviderSettings.tsx](../src/src/ProviderSettings.tsx) | Отдельная конфигурация подключения и поиск/выбор моделей из временного каталога |
| [TagEditor.tsx](../src/src/TagEditor.tsx) | Назначение тегов, выбор существующих и построение списка тегов workspace из метаданных чатов |
| [BranchSource.tsx](../src/src/BranchSource.tsx) | Строка происхождения ветки в sidebar и отложенная загрузка текста сообщения для подсказки |
| [ContextPanel.tsx](../src/src/ContextPanel.tsx) | Оценка заполнения контекста и раздельный показ выделенного окна и паспортного предела модели |
| [folder-drag.css](../src/src/folder-drag.css) | Перетаскивание папок и масштабирование иконки по размеру шрифта sidebar |
| [appearance.ts](../src/src/appearance.ts), [themes.ts](../src/src/themes.ts) | Шрифты, темы и CSS-переменные |
| [styles.css](../src/src/styles.css), [sidebar-menu.css](../src/src/sidebar-menu.css), [markdown.css](../src/src/markdown.css) | Основная раскладка, sidebar/контекстные меню и рендеринг содержимого |
| [lib.rs](../src/src-tauri/src/lib.rs), [menu.rs](../src/src-tauri/src/menu.rs) | Регистрация команд, жизненный цикл окна и меню |
| [conversations.rs](../src/src-tauri/src/conversations.rs), [conversation_format.rs](../src/src-tauri/src/conversation_format.rs) | Модель и операции с беседами; отдельно сериализация/парсинг Markdown и метаданных |
| [conversations/folders.rs](../src/src-tauri/src/conversations/folders.rs), [conversations/search.rs](../src/src-tauri/src/conversations/search.rs) | Операции папок и поиск для UI/tools; общие проверки и запись остаются в repository |
| [providers.rs](../src/src-tauri/src/providers.rs), [provider_catalog.rs](../src/src-tauri/src/provider_catalog.rs) | Генерация, streaming, thinking и контекст модели; отдельно каталог доступных моделей провайдеров |
| [providers/request.rs](../src/src-tauri/src/providers/request.rs) | Сборка сообщений, skills, изображений и ссылок в LLM-запрос; общий бюджет ссылок и tool-контекст |
| [providers/stream.rs](../src/src-tauri/src/providers/stream.rs) | Поток ответа, отмена ожидания, промежуточные события и переход между раундами tools |
| [providers/tool_session.rs](../src/src-tauri/src/providers/tool_session.rs) | Распознавание tool calls, бюджет и выполнение раунда, события аргументов/результата и восстановление после ошибок |
| [providers/checkpoint.rs](../src/src-tauri/src/providers/checkpoint.rs) | Потоковый draft в памяти и терминальное сохранение ответа/partial/ошибки |
| [openai_thinking_registry.rs](../src/src-tauri/src/openai_thinking_registry.rs) | Локальные проверенные режимы reasoning для точных ID моделей OpenAI |
| [settings.rs](../src/src-tauri/src/settings.rs) | Настройки, ключи, представление без секретов и переключение workspace |
| [crypto.rs](../src/src-tauri/src/crypto.rs) | Пароли, ключи в памяти, шифрование тела и assets |
| [attachments.rs](../src/src-tauri/src/attachments.rs) | Копирование вложений, внешние ссылки, перенос assets при ветвлении |
| [tools.rs](../src/src-tauri/src/tools.rs) | Каталог встроенных tools, разрешения операции, файловые операции и чтение веб-страниц |
| [python_tool.rs](../src/src-tauri/src/python_tool.rs) | Bundled CPython WASI, кэш компиляции Wasmtime, отдельный экземпляр на вызов и отмена |
| [skills.rs](../src/src-tauri/src/skills.rs) | Каталог стандартных папок skills, загрузка выбранных инструкций и предпочтения workspace |
| [state.rs](../src/src-tauri/src/state.rs) | Активный корень workspace и разрешение выхода |

App больше не содержит реализацию основных экранов sidebar, сообщений, composer и диалогов настроек/workspace/шифрования, но всё ещё содержит часть небольших диалогов и обработчики навигации. Операции папок и поиск вынесены из `conversations.rs`; модель, запись и импорт пока остаются в нём. `providers.rs` координирует команды генерации и проверяет модели; запрос, streaming, tool-сессия и сохранение вынесены в отдельные модули.

## Настройки и состояние

`src/keybindings.json` — общий реестр команд, значений по умолчанию и зарезервированных сочетаний для TypeScript и Rust. `settings.json` хранит только переопределения (`""` отключает команду); старые настройки получают пустую карту. UI и backend проверяют формат и конфликты. Изменения применяются после Save settings: меню обновляет accelerators существующих пунктов, composer и подсказки читают те же назначения. Во время диалогов и inline edit accelerators команд приложения сняты, стандартные системные пункты сохранены.

Общие размеры, focus-стили полей и кнопки настроек определены в `settings-dialog.css`; `provider-settings.css` задаёт расположение и специальные состояния провайдеров, а `theme-controls.css` — применение палитры. Геометрия проверяется браузерными сценариями, а не сравнением текста CSS.

Rust хранит `StoredSettings` с ключами. Интерфейс получает `SettingsView` / `AppSettings`: вместо ключа передаётся только `has_api_key`. `SettingsInput` позволяет заменить ключ; пустое значение сохраняет прежний ключ, `remove_api_key` удаляет его.

Выбор workspace и настройки провайдеров записываются в файл конфигурации. Создание workspace и подключение существующего — разные backend-команды: открытие проверяет `.chatmark/archive/` и `.chatmark/assets/` и не создаёт структуру в произвольной папке. Миграций структуры workspace и Markdown-формата нет. Удаление workspace из списка не удаляет файлы. UI хранит последний разговор, папку и вкладку отдельно для каждого workspace в localStorage; ширина и видимость sidebar общие. Данные беседы приходят из файлов; localStorage не является хранилищем сообщений.

App держит draft настроек, preview оформления, выбранный разговор, вложения и диапазон Compact. Идентичность операции и потоковые строки вынесены в `useGenerationOperation`; `generationActions` координирует отправку/Continue/Compact и проверяет актуальность операции перед применением результата. Контроллер получает снимок исходных данных и callbacks экрана, а реестр операций и выбранный chat ID проверяет через живые ссылки. `useConversationEdits` хранит редактор и Undo. Глобального store нет. Формат и типы Rust/TypeScript поддерживаются вручную.

Теги не имеют отдельного хранилища: каждый разговор содержит массив `tags` в YAML frontmatter. Sidebar строит каталог из метаданных активных и архивных разговоров. `tag:имя` в поиске проверяет точное совпадение по метаданным, включая заблокированные зашифрованные чаты. Команда `delete_conversation_tag` меняет только frontmatter всех совпавших файлов, оставляя тело (включая зашифрованное) неизменным. Это последовательная операция над файлами, пока без транзакционного отката при сбое посередине.

Начальная загрузка сначала отображает настройки и чаты с диска, затем запускает фоновый `refresh_ollama_models`. Backend запрашивает каталоги Ollama параллельно и возвращает `provider_id` и доступные ID, не записывая их в настройки. UI держит каталог только в памяти и применяет результат, если конфигурация подключения не изменилась. Поле `provider.models` остаётся пользовательским списком выбранных моделей; новые модели появляются в Settings → Providers, но не включаются автоматически. Фоновый запрос ограничен пятью секундами для каждого подключения.

Для выбора модели ID запроса отделён от подписи: `modelCatalog.ts` объединяет каталог и выбранные ID в записи `id`, `displayName`, `nameSource`, `selected`. OpenRouter, Anthropic и Gemini используют имена из каталога, когда провайдер их сообщает; для остальных или при отсутствии имени показывается сохранённая подпись либо ID. `model_names` сохраняет подписи выбранных моделей, чтобы они оставались читаемыми без доступа к каталогу.

`SettingsWriteState` сериализует Save settings и переключение workspace. Frontend проверяет актуальность подключения перед принятием каталога. `select`/`refresh` используют поколения запросов и workspace, поиск игнорирует результат после cleanup эффекта. `useGenerationOperation` хранит отдельные операции по chat ID и проверяет принадлежность к текущему поколению workspace перед применением результата. Переключение беседы сохраняет фоновые генерации; смена workspace отменяет и инвалидирует их. Позднее завершение старой операции не подменяет выбранный разговор. Защита остальных асинхронных мутаций проверяется отдельно по сценарию.

## Генерация

Данные результата Compact передаются через `CompactSummary`; зависимости запуска задачи — через `ScheduledReplyEnvironment`, а выполнения tool-раунда — через `ToolRoundEnvironment`. Это внутренние структуры, IPC и формат Markdown не меняются. Протокольные тесты streaming находятся в `providers/stream/tests.rs`, отдельно от рабочего кода. Строгий Clippy проходит; исключения по числу аргументов оставлены только у двух команд Tauri с явно указанной причиной.

Опрос scheduled tasks вынесен из App в `hooks/useScheduledTaskPolling.ts`: один запрос за раз, отмена устаревших результатов при смене workspace, обновление по таймеру/focus и явный refresh после действий. App отвечает за уведомления и безопасную перезагрузку выбранной беседы.

Backend опроса переиспользует найденные определения и одну историю на задачу для last-run/unread. Проверка launchd имеет ограниченный кэш статуса на 30 секунд в `tasks/registration.rs`; изменения регистрации сбрасывают его. Содержимое бесед и определения между опросами не кэшируются. Для секундного опроса прогресса `tasks/repository.rs` хранит до 4 096 подсказок task ID → ID/путь беседы в памяти. Попадание проверяет безопасный путь, владельца и свежий frontmatter; при устаревшем пути выполняется повторный поиск.

Перед генерацией `get_model_thinking_options` определяет доступные режимы для выбранной модели: Ollama `/api/show` (`thinking.values`), OpenRouter `/api/v1/model/:author/:slug` (`reasoning`), прямой OpenAI — локальный реестр точных ID. OpenAI Models API не сообщает допустимые уровни reasoning, поэтому неизвестные ID не угадываются и получают только Auto. Для остальных подключений режимы из настроек считаются непроверенными. Единый resolver возвращает `verified` (режимы подтверждены), `unknown` (сведений нет или режимы заданы вручную) либо `unavailable` (проверка завершилась ошибкой); UI и поток генерации используют один результат и одну проверку режима. Выбор пользователя хранится в WebView localStorage по паре `(provider ID, model ID)` и применяется при загрузке активного разговора, создании черновика и смене модели; это не часть переносимого workspace и не меняет исторические данные сообщений. При `unavailable` выбранный режим сохраняется в интерфейсе, но отправить запрос можно только с Auto. Auto не передаёт `reasoning_effort`; Off задаёт нулевое усилие только когда режим доступен. Backend повторяет проверку перед отправкой, так что устаревший UI или сохранённый режим не могут тихо отправить неподдерживаемый уровень. Сохранение настроек подключения принудительно повторяет проверку, даже если URL не изменился. Реестр OpenAI обновляется вручную по официальной документации модели; его тесты намеренно запрещают распространять запись на похожие ID и snapshots.

При отправке интерфейс сохраняет конфигурацию разговора, добавляет пользовательское сообщение, затем вызывает `generate_reply`. Rust создаёт сообщение assistant с `interrupted: true` до запроса. `chat_request` собирает активные сообщения, исключает Note и явно исключённые ID, учитывает параметры system prompt и summary.

Ссылки на разговоры и сообщения добавляют выбранное содержимое и пути вложений. Все ссылки в одном запросе делят бюджет 60 000 символов; обрезанный фрагмент помечается, последующие ссылки после исчерпания бюджета не загружаются. Ссылки на зашифрованные разговоры пока отклоняются. Выбранные skills добавляются в system prompt, без изменения пользовательского текста.

`genai` получает ServiceTarget с адаптером, адресом и авторизацией. Ollama использует нативный адаптер: для генерации `/v1` удаляется из Base URL. Список моделей при стандартной конфигурации запрашивается через совместимый `/v1/models`. Для экрана Providers команда `preview_provider_models` получает каталог из несохранённой конфигурации, при необходимости подставляя уже сохранённый ключ по ID; результат не записывается в настройки. Выбранные модели — отдельное поле `models`.

Команда `get_model_context` для Ollama обращается к нативным `/api/ps` и `/api/show`. Первое значение — реально выделенное окно только для запущенной модели, второе — максимум по метаданным модели. Размер не угадывается по имени: когда выделенное окно недоступно, UI берёт необязательный ручной `context_windows[model]` из настроек провайдера; без него строка Estimated context показывает только оценку, без знаменателя. Запрос выполняется при открытии панели, смене модели, завершении генерации и ручном обновлении.

Content/reasoning chunks update an in-memory `StreamDraft` and are emitted immediately through `generation-chunk`. The conversation file is saved only when generation finishes, is stopped, or fails, including its partial text, reasoning and terminal metadata. A new empty assistant message is not persisted before the request. Continue preserves its existing text/reasoning prefix. Abrupt process termination can lose the entire current unsaved answer; this is an intentional trade-off, not crash recovery.

Markdown-рендерер мемоизирован по тексту и обработчику ссылок: chunks текущего ответа не заставляют повторно разбирать текст завершённых сообщений. Обработчик ошибки ссылки в App имеет стабильную идентичность. Частота UI-обновлений не ограничена. Методика и результаты профилирования находятся в [streaming-ui-measurements.md](streaming-ui-measurements.md).

Подсветка обычных блоков кода включается меткой языка: Python, JavaScript, TypeScript, JSON, Bash, Rust, Go, C, C++, SQL, HTML, CSS и YAML, включая стандартные aliases (`py`, `js`, `ts`, `sh`, `yml`, `golang`). Блоки без метки, plain text и неизвестные языки остаются текстом; автоматическое угадывание выключено. Реестр грамматик создаётся один раз, а подсветка работает с отдельным AST каждого сообщения. Текст кода и пробелы сохраняются для копирования. Цвета синтаксиса определены для каждой темы; контраст относительно фона кода корректируется до 4.5:1. Аргументы tools не проходят через эту подсветку.

`generation-status` тоже отправляется из Rust, но сейчас frontend на него не подписан. Управление экраном в основном зависит от завершения invoke. Backend хранит `watch::Sender<bool>` для каждой операции; Stop посылает сигнал, а `tokio::select!` отменяет ожидание открытия stream, следующего chunk или результата tool. Для Python отмена сигнализирует гостевому процессу через epoch interruption. Операция освобождается RAII-guard при возврате, включая ошибки. Backend допускает параллельные беседы, но запрещает две операции над одним разговором, включая сочетание reply/Compact.

Continue дописывает ответ с сохранением префикса. Compact использует отдельный ID операции `compact:<conversation-id>` и изменяет исходный разговор только после успешного summary. Выбранные для Compact провайдер и модель передаются отдельно от настроек чата и сохраняются в summary; проверка согласия для зашифрованного чата использует именно выбранного провайдера. Диапазон проверяется среди видимых активных сообщений до запроса и повторно перед записью. Во время Compact интерфейс показывает временную карточку Summary на месте выбранного диапазона с потоковым текстом, thinking и текущей скоростью; завершённая карточка сохраняет reasoning и итоговую скорость. Остановка или ошибка убирает превью без изменения исходных сообщений.

После ошибки UI повторно загружает сохранённый partial только для актуальной операции. Фоновый ответ не подменяет выбранную беседу; завершённая генерация зашифрованного фонового чата блокирует его. Streaming no longer rewrites or re-encrypts the conversation on every chunk. Scheduled-task runtime/progress journals remain separate from the conversation's terminal-only saving policy.

## Встроенные инструменты и Python

The ChatGPT Plan adapter maps copied user images to Responses `input_image` parts with base64 data URLs. It uses the same asset reader, decryption and external-provider consent as other providers. Text-only history remains text; mixed image messages preserve their ordered parts across stateless tool/retry requests. No Files API upload or remote image URL forwarding is introduced. See [image input](chatgpt-provider.md#image-input) for formats, limits and verification.

`ToolAccess` задаёт включённые группы файловых и веб-tools; один набор правил используется при выдаче schemas и проверке вызова. `ToolOperationContext` связывает их с workspace и текущей беседой. Чтение внутри `.chatmark` разрешает assets текущей незашифрованной беседы, assets целиком связанных разговоров и конкретные вложения явно связанных сообщений. Остальная служебная папка закрыта. Создание и удаление разрешены только в виртуальном `outputs/`, который соответствует `.chatmark/outputs/`; симлинки и выход за workspace отклоняются. Файлы, оставшиеся в assets после удаления сообщения, сохраняются для Undo/веток и доступны tools текущей беседы.

Цикл tools ограничен 25 выполнениями на ответ; отдельных лимитов 5 вызовов в пакете или 8 раундов больше нет. Пакеты выполняются последовательно в пределах остатка бюджета; для невыполненных заявок возвращаются ответы о лимите с исходными call ID. Общий объём результатов составляет 48 000 символов для файловых tools или 120 000 при включённых веб-tools. После исчерпания бюджета или ошибки формата tool call модель получает финальный запрос с уже полученными результатами и без tools. Инструменты возвращают постраничные данные; модель должна продолжить чтение по указателям, если нужна оставшаяся часть. Детали форматов и доступа описаны в [built-in-tools.md](built-in-tools.md).

CPython 3.14.7 и стандартная библиотека входят в ресурсы приложения; системный Python не используется. Wasmtime компилирует WASM при первом обращении и сохраняет машинный код в app cache `python-wasm`. `OnceLock` переиспользует Engine/Module внутри процесса, однако каждый вызов создаёт отдельный Store и экземпляр Python. Состояние переменных между вызовами не сохраняется. Десятисекундный лимит относится к выполнению гостя, а подготовка runtime выполняется до него. Рабочие файлы и сеть гостю не предоставляются; пакеты устанавливать нельзя. Допустимы 8 000 байт кода, 12 000 байт каждого потока вывода и 256 MiB гостевой памяти.

Замеры запуска и размера пакета, команда воспроизведения и ограничения измерений приведены в [python-runtime-measurements.md](python-runtime-measurements.md). Решение менять runtime следует принимать по этим данным и требованиям к пакетам/файлам, а не по одному размеру WASM.

## Файлы и безопасность

`checked_directory` проверяет каждый существующий компонент пути назначения через `symlink_metadata`. Общий путь сохранения бесед и операции папок отклоняют symlink; обход дерева использует тип записи без разыменования. Unix-регрессии находятся в `conversations/folder_symlink_tests.rs` и проверяют сохранность внешних целей при отклонении операций. Проверки путей не заменяют файловые операции относительно открытого дескриптора каталога и не устраняют гонку с внешней подменой компонентов.

Все команды работы с разговором используют активный `WorkspaceState`. Формат версии 1 описан в [storage.md](storage.md). SQLite и watcher изменений файлов не реализованы. Listing and text search still scan Markdown. ID-based loading and saving use a disposable in-memory path index in `conversations/path_index.rs`.

The index stores only `workspace → ID → path`, never message text or metadata snapshots. Listings and ID scans populate it; create/import/fork, rename, moves, archive/restore and deletion update or invalidate affected hints. Every hit checks path components for symlinks, reads the current file and verifies its frontmatter ID. A missing path or changed ID falls back to the normal scan, so external moves, edits, deletions and changes made by a separate scheduled process are discovered without a watcher. Misses are not cached. The index is bounded to eight recently used workspace roots and 50,000 paths per root; eviction only triggers a later scan, not a limit on workspace size. No database or index file is created, and restarting rebuilds hints from Markdown.

Запись отдельных Markdown-файлов и настроек выполняется через временный файл и замену. Это не транзакция для группы «чат + assets + папка»: ошибку посреди такой операции нужно рассматривать отдельно.

Перетаскивание папки вызывает `move_conversation_folder`: сервер проверяет путь, существование назначения и запрет циклического вложения, затем перемещает каталог и обновляет пути в метаданных архивных разговоров. Переименование использует ту же операцию переноса. Sidebar не показывает Archive как дерево папок.

Ключи разблокированных чатов находятся в `UnlockedChats` под Mutex и обёрнуты в Zeroizing. Содержимое открытого чата передаётся в webview для отображения. React-строки, clipboard и ранее созданные копии состояния не гарантируют немедленное стирание из памяти.

Скопированные файлы шифруются; файлы по внешним ссылкам не преобразуются. Сохранение беседы отклоняется, если состояние шифрования или crypto-метаданные входящего снимка расходятся с файлом на диске: старый Undo-снимок не может заменить зашифрованный файл открытым Markdown. UI очищает Undo при смене состояния шифрования. API-ключи в `settings.json` защищены правами доступа, но не отдельным шифрованием. Текущий Tauri CSP равен `null`; raw HTML не включён в ReactMarkdown, KaTeX работает с `trust: false`.

## Проверки и сборка

Команды разработки приведены в [README](../README.md). Кроме тестов дерева, редактирования, тем и формул, есть DOM-тесты асинхронных сценариев App в jsdom с управляемыми сетевыми Promise. Rust-тесты проверяют формат, папки, шифрование и обновление каталога изменённого подключения. Полноценного E2E-набора нет. Успех этих тестов не подтверждает все desktop-сценарии и работу внешних API.

`npm run build` проверяет TypeScript и создаёт Vite dist. `npm run tauri:build:app` дополнительно собирает Rust и macOS app через [build-app.mjs](../src/scripts/build-app.mjs). Скрипт не содержит отдельного ручного вызова codesign; системная обработка bundle зависит от Tauri/toolchain.

Скрипт блокирует параллельные сборки, создаёт временный JSON-overlay версии, заранее записывает следующий номер и откатывает его при обычной ошибке. Принудительный kill может оставить lock или увеличенный номер. Это известное ограничение, а не гарантия счётчика только успешных сборок.

Lock-файлы npm и Cargo фиксируют зависимости. В Cargo используется `genai 0.7.0-rc.1`; обновление версии следует планировать после проверки streaming, reasoning и всех адаптеров. Автоматически менять зависимости в рамках документационного аудита не требуется.
