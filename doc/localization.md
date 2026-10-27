# Interface localization

Settings → Language offers **System**, **English** and **Russian**. System follows the WebView's primary language: Russian for `ru`/`ru-*`, English otherwise. Existing settings default to System without a migration. The preference belongs to the application, applies across workspaces and is included in settings export.

Selection previews immediately across the application and settings dialog. Save settings persists it; Cancel restores the saved language. Changing language updates the document's `lang`, date/number formatting, control labels, accessibility names, native file-picker titles and application menu. Native menus are replaced once for an explicit language change; ordinary chat navigation continues to update existing menu items incrementally.

Conversation content, document titles, folder paths, provider/model names, skill content, model prompts and generated articles are data and are not translated. Provider/operating-system diagnostics and tool-result details can retain their original language. Switching the interface does not rewrite workspace files or instruct the model to change its response language.

## Catalog and extension

`src/src/i18n.tsx` supplies a small React context and `useI18n()`; there is no additional runtime dependency. English interface text is the source key and fallback. `src/src/locales/ru.json` contains Russian translations and is shared with the Rust native-menu implementation. Translated strings remain ordinary React text. Interpolation replaces named parameters once and never interprets parameter values as translation keys or HTML.

Use `t("Save settings")` for interface text and named parameters for dynamic labels. Keep IDs, enum values, shortcuts, paths and user text unchanged. Wrap only interface labels from owned registries, not user-provided document/model names. Known streaming-progress messages have bounded patterns for their counters; unknown diagnostics fall back to the original text.

To add a language, add its catalog, extend the supported language/locale types, resolver and Settings selector, and extend the Rust settings validation and menu catalog lookup. Keep English fallback for unavailable translations. Verify Save/Cancel/restart behavior and layout with longer labels, alongside the existing English regressions.

Tests cover system resolution, fallback/interpolation, streamed counters, catalog placeholders, preview cancellation, persistent settings/restart, unchanged conversation text, native-menu catalog sharing and Russian settings layout at compact/wide viewports. Native permission prompts controlled by macOS continue to use the operating system's localization.
