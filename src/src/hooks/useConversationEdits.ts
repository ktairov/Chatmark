import { useEffect, useState } from "react";
import { withEditedMessage, type Conversation, type Message } from "../model";

export function useConversationEdits(
  conversation: Conversation | null,
  persist: (conversation: Conversation) => Promise<boolean>,
  showError: (error: string) => void,
) {
  const [undoSnapshot, setUndoSnapshot] = useState<Conversation | null>(null);
  const [editingMessage, setEditingMessage] = useState<Pick<Message, "id" | "content" | "role"> | null>(null);

  useEffect(() => {
    if (!undoSnapshot) return;
    const timer = window.setTimeout(() => setUndoSnapshot(null), 8000);
    return () => window.clearTimeout(timer);
  }, [undoSnapshot]);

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
      setUndoSnapshot(snapshot);
      setEditingMessage(null);
    }
  }

  function deleteMessage(message: Message) {
    if (!conversation) return;
    setUndoSnapshot(structuredClone(conversation));
    const index = conversation.messages.findIndex(item => item.id === message.id);
    void persist({ ...conversation, messages: conversation.messages.map((item, position) => position === index
      ? { ...item, state: "deleted" as const } : position > index ? { ...item, inconsistent: true } : item) });
  }

  async function undoLastChange() {
    if (!undoSnapshot || undoSnapshot.id !== conversation?.id) return;
    const snapshot = undoSnapshot;
    setUndoSnapshot(null);
    if (snapshot.encrypted !== conversation.encrypted) return;
    if (!await persist(snapshot)) setUndoSnapshot(snapshot);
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
