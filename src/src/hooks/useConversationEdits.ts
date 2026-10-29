import { useState } from "react";
import { useNoticeTimeout } from "./useNoticeTimeout";
import { withEditedMessage, type Conversation, type Message } from "../model";
import { undoMessageChange } from "../conversationUndo";

export function useConversationEdits(
  conversation: Conversation | null,
  persist: (conversation: Conversation) => Promise<boolean>,
  showError: (error: string) => void,
) {
  const [undo, setUndo] = useState<{before: Conversation; after: Conversation} | null>(null);
  const undoSnapshot = undo?.before || null;
  const setUndoSnapshot = (_snapshot: null) => setUndo(null);
  const [editingMessage, setEditingMessage] = useState<Pick<Message, "id" | "content" | "role"> | null>(null);

  useNoticeTimeout(undoSnapshot, () => setUndoSnapshot(null));

  const editMessage = (message: Message) => setEditingMessage({ id: message.id, content: message.content, role: message.role });

  async function saveEditedMessage() {
    if (!conversation || !editingMessage) return;
    const snapshot = structuredClone(conversation);
    const next = withEditedMessage(conversation, editingMessage.id, editingMessage.content, new Date().toISOString());
    if (!next) {
      showError("The message no longer exists in this conversation.");
      setEditingMessage(null);
      return;
    }
    if (await persist(next)) {
      setUndo({before: snapshot, after: next});
      setEditingMessage(null);
    }
  }

  async function deleteMessage(message: Message) {
    if (!conversation) return;
    const snapshot = structuredClone(conversation);
    const index = conversation.messages.findIndex(item => item.id === message.id);
    const next = { ...conversation, messages: conversation.messages.map((item, position) => position === index
      ? { ...item, state: "deleted" as const } : position > index ? { ...item, inconsistent: true } : item) };
    if (await persist(next)) setUndo({before: snapshot, after: next});
  }

  async function undoLastChange() {
    if (!undo || !conversation || undo.before.id !== conversation.id) return;
    const next = undoMessageChange(conversation, undo.before, undo.after);
    if (!next) {
      showError("The affected messages changed after this action. Undo was not applied.");
      return;
    }
    const change = undo;
    setUndo(null);
    if (!await persist(next)) setUndo(change);
  }

  function restoreHidden() {
    if (!conversation) return;
    void persist({ ...conversation, messages: conversation.messages.map(message => message.state === "deleted" || message.state === "excluded"
      ? { ...message, state: "active" as const } : message) });
  }

  function toggleContextMessage(id: string) {
    if (!conversation) return;
    const excluded = new Set(conversation.context.excluded_message_ids);
    if (excluded.has(id)) excluded.delete(id); else excluded.add(id);
    void persist({ ...conversation, context: { ...conversation.context, excluded_message_ids: [...excluded] } });
  }

  return { undoSnapshot, setUndoSnapshot, editingMessage, setEditingMessage, editMessage, saveEditedMessage,
    deleteMessage, undoLastChange, restoreHidden, toggleContextMessage };
}
