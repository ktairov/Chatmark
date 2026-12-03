# Faithful context compaction

> Historical notes from the Tauri era. For the current Go app, see the [README](../README.md) and [architecture](architecture.md).

Compact creates a detailed Markdown handoff of a selected continuous range, not a short abstract. Source messages remain stored and can be restored with **Restore range** after successful compaction.

## Request preparation

- Selected messages are packaged as a single source transcript followed by an explicit compaction task, rather than sent as an ordinary conversation to continue.
- Selected notes, summaries, and system-role messages remain source data. Conversation skill selections do not apply to Compact.
- Shared attachment and reference preparation is retained. Referenced conversations still have the existing shared 60,000-character budget; Compact does not promise to include unlimited reference content.
- The default instruction preserves distinct facts, numbers, units, decisions, constraints, links, actionable code, headings, and meaningful table rows. Its 40–70% length guideline is not a hard target.
- Rust and the settings editor share `src/src-tauri/prompts/compact.md`. The exact previous default resolves to the new default; custom instructions are preserved.

## Quality guard and retry

Before applying a summary, Compact checks for obvious information collapse:

1. Empty output is rejected.
2. For at least 3,000 non-whitespace source characters, output below 15% of that length is suspicious.
3. If the source has at least four non-separator Markdown table rows, a result with no table and below 40% of source length is suspicious. Fenced code is excluded from table counting.

These checks are heuristics, not semantic validation. They can reject a valid very short summary of repetitive input and cannot detect every missing fact or table row. No embeddings or additional judge model are involved.

A suspicious result triggers one fresh generation using the same complete source and targeted correction. The rejected preview and reasoning are cleared rather than concatenated with the new attempt. The quality retry can incur a second paid model request. Transport retries remain governed by the existing stream-recovery policy.

If the second result also fails, or generation fails or is stopped, Compact reports the problem and does not mark any source messages as compacted. Only an accepted result reaches `apply_compact`.

## Visible sizes

Completed summaries show source and summary character counts when all source messages remain available. The tooltip shows the retained percentage and warns that text length does not guarantee fidelity. This complements the existing token estimates and generation speed.
