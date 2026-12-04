# Conversation links in Markdown

The conversation menu's **Copy link** action copies a stable address. Chatmark understands conversation and message links:

```text
chatmark://conversation/<conversation-id>
chatmark://conversation/<conversation-id>#<message-id>
```

Bare addresses, angle-bracket autolinks, and inline-code addresses render as a short **Open conversation** link. Links with an explicit Markdown label retain that label. A message fragment opens the conversation and scrolls to the target message. Stable IDs remain useful after a rename or move.

Workspace-relative Markdown links such as `[Royal titles](History/royal_titles.md)` also open in the current workspace. Percent-encode spaces in explicit destinations. Inline-code references to valid conversation paths are clickable, too. Source Markdown and fenced code examples are preserved.

Chatmark resolves in-app links within the active workspace. Invalid targets report an error. HTTP, HTTPS, and mail links are handed to the system opener.
