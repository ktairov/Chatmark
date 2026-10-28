import { api } from "./api";
import type { PendingImage } from "./Composer";
import type { Attachment, Conversation } from "./model";

export function queueConversationChange(
  inFlight: Map<string, Promise<Conversation | null>>,
  key: string,
  source: Conversation,
  change: (current: Conversation) => Conversation,
  isCurrent: () => boolean,
): Promise<Conversation | null> {
  const previous = inFlight.get(key);
  const operation = (async () => {
    const base = previous ? await previous : source;
    if (!base || !isCurrent()) return null;
    return api.save(change(base));
  })();
  inFlight.set(key, operation);
  const cleanup = () => { if (inFlight.get(key) === operation) inFlight.delete(key); };
  void operation.then(cleanup, cleanup);
  return operation;
}

export async function saveStoredConversation(
  next: Conversation,
  draftId: string | null,
  inFlight: Map<string, Promise<Conversation>>,
): Promise<Conversation> {
  if (draftId !== next.id) return api.save(next);
  const pending = inFlight.get(draftId);
  if (pending) {
    const stored = await pending;
    return api.save({ ...next, id: stored.id, created_at: stored.created_at, updated_at: stored.updated_at });
  }
  const operation = (async () => {
    const created = await api.create({
      title: next.title,
      default_provider: next.default_provider,
      default_model: next.default_model,
      system_prompt: next.system_prompt,
      tags: next.tags,
      folder: next.folder,
    });
    return api.save({ ...next, id: created.id, created_at: created.created_at, updated_at: created.updated_at });
  })();
  inFlight.set(draftId, operation);
  try { return await operation; }
  finally { if (inFlight.get(draftId) === operation) inFlight.delete(draftId); }
}

type OutgoingMessage = {
  text: string;
  attachments: Attachment[];
  images: PendingImage[];
  skillIds: string[];
};

export async function appendOutgoingMessage(
  conversation: Conversation,
  outgoing: OutgoingMessage,
  isCurrent: () => boolean,
  onAppended: () => void,
): Promise<Conversation | null> {
  const imageAttachments = await Promise.all(outgoing.images.map(image => api.attachImage(conversation.id, image.data, image.mimeType)));
  if (!isCurrent()) return null;
  let updated = await api.append(conversation.id, {
    role: "user",
    content: outgoing.text,
    attachments: [...outgoing.attachments, ...imageAttachments],
    skill_ids: outgoing.skillIds,
  });
  onAppended();
  if (!isCurrent()) return null;
  if (updated.title === "New conversation") {
    updated.title = outgoing.text.replace(/\s+/g, " ").slice(0, 64)
      || (outgoing.images.length || outgoing.attachments.some(item => item.kind === "image") ? "Image" : "Attachment");
    updated = await api.save(updated);
  }
  return isCurrent() ? updated : null;
}
