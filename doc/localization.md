# Interface localization

**Settings → Language** offers **System**, **English**, and **Russian**. System uses the locale reported by MyGo. Russian locales use the Russian catalog and other locales use English.

Selecting a language previews interface labels immediately. **Save settings** persists the application preference, and **Cancel** restores the saved selection. The interface and application menu share the same catalog. Conversation content, paths, prompts, and provider or model names are displayed as supplied.

## Translation catalog

`src/internal/desktop/ru.json` contains the Russian translations and is embedded by `src/internal/desktop/appearance.go`. Use the English source label as the key in `a.t("Save settings")`. English remains the fallback for missing keys. Substitute placeholder values after translating the surrounding interface text.

Verify language changes, cancel and save behavior, menu updates, and longer labels in the native UI. System-owned dialogs use the operating system's language.
