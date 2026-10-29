import type { Conversation, Message } from "./model";

const editableFields = ["content", "state", "summary_edits", "inconsistent"] as const;
const equal = (left: unknown, right: unknown) => JSON.stringify(left) === JSON.stringify(right);

export function undoMessageChange(current: Conversation, before: Conversation, after: Conversation): Conversation | null {
  if (current.id !== before.id || current.id !== after.id || current.encrypted !== before.encrypted) return null;
  const expected = new Map(after.messages.map(message => [message.id, message]));
  const actual = new Map(current.messages.map(message => [message.id, message]));
  const patches = new Map<string, Partial<Message>>();
  for (const previous of before.messages) {
    const result = expected.get(previous.id);
    if (!result) return null;
    const changed = editableFields.filter(field => !equal(previous[field], result[field]));
    if (!changed.length) continue;
    const message = actual.get(previous.id);
    if (!message || changed.some(field => !equal(message[field], result[field]))) return null;
    patches.set(previous.id, Object.fromEntries(changed.map(field => [field, previous[field]])));
  }
  return {...current, messages: current.messages.map(message => patches.has(message.id) ? {...message, ...patches.get(message.id)} : message)};
}
