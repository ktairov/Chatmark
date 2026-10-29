import { api } from "./api";
import { appendOutgoingMessage } from "./conversationActions";
import type { PendingImage } from "./Composer";
import type { GenerationOperation, useGenerationOperation } from "./hooks/useGenerationOperation";
import { errorMessage, type Attachment, type Conversation, type Message } from "./model";
import { withPreferredThinkingMode } from "./modelThinkingPreferences";

type Operations = Pick<ReturnType<typeof useGenerationOperation>,
  "operationFor" | "operationIsCurrent" | "beginOperation" | "renameOperation" | "finishOperation">;

export type OutgoingDraft = { text: string; attachments: Attachment[]; images: PendingImage[]; skillIds: string[] };

type GenerationContext = {
  conversation: Conversation | null;
  busy: boolean;
  outgoing: OutgoingDraft;
  tools: { files: boolean; web: boolean };
  operations: Operations;
  allowExternal: (conversation: Conversation, providerId?: string | null) => boolean;
  saveStored: (conversation: Conversation) => Promise<Conversation>;
  refreshList: (workspace: number) => Promise<void>;
  backgroundLocks: Map<string, Promise<void>>;
  view: {
    activeId: () => string;
    isVisible: (operation: GenerationOperation) => boolean;
    showConversation: (conversation: Conversation) => void;
    clearDraft: () => void;
    restoreDraft: (draft: OutgoingDraft) => void;
    clearOneOffSkills: () => void;
    resetCompact: () => void;
    clearToolActivity: (id: string) => void;
    showError: (message: string) => void;
  };
};

// Each action captures the state that started it. Applying results always checks
// the live operation registry and selection supplied by App.
export function createGenerationActions(context: GenerationContext) {
  const { conversation, busy, outgoing, tools, operations, view } = context;
  const { operationFor, operationIsCurrent, beginOperation, renameOperation, finishOperation } = operations;

  async function finish(operation: GenerationOperation) {
    const lock = operationIsCurrent(operation) && operation.encrypted && !view.isVisible(operation);
    finishOperation(operation);
    if (!lock) return;
    view.clearToolActivity(operation.conversationId);
    const pending = api.lock(operation.conversationId);
    context.backgroundLocks.set(operation.conversationId, pending);
    try { await pending; }
    catch (error) { view.showError(errorMessage(error)); }
    finally {
      if (context.backgroundLocks.get(operation.conversationId) === pending) context.backgroundLocks.delete(operation.conversationId);
    }
  }

  async function showResult(operation: GenerationOperation, updated: Conversation) {
    if (!operationIsCurrent(operation)) return;
    if (view.isVisible(operation)) view.showConversation(withPreferredThinkingMode(updated));
    await context.refreshList(operation.workspace);
  }

  async function reloadPartial(operation: GenerationOperation) {
    if (!operation.backendStarted || !operationIsCurrent(operation)) return;
    try { await showResult(operation, await api.load(operation.conversationId)); }
    catch { /* Keep the visible snapshot if a checkpoint cannot be loaded. */ }
  }

  async function replyFailed(operation: GenerationOperation, error: unknown) {
    if (!operationIsCurrent(operation)) return;
    await reloadPartial(operation);
    if (operationIsCurrent(operation) && !operation.stopRequested) view.showError(errorMessage(error));
  }

  function generate(id: string) {
    return tools.files || tools.web ? api.generate(id, tools.files, tools.web) : api.generate(id);
  }

  async function send(generateReply = true) {
    if (!conversation || (!outgoing.text.trim() && !outgoing.images.length && !outgoing.attachments.length)
      || busy || operationFor(conversation.id)
      || (generateReply && conversation.default_provider && conversation.default_model && !context.allowExternal(conversation))) return;
    const draft = { ...outgoing, text: outgoing.text.trim() };
    let appended = false;
    const operation = beginOperation(conversation.id, generateReply ? "reply" : "preparing", conversation.encrypted);
    if (!operation) return;
    if (generateReply) view.clearToolActivity(conversation.id);
    view.clearDraft();
    try {
      const configured = await context.saveStored(conversation);
      if (configured.id !== operation.conversationId) renameOperation(operation, configured.id);
      if (!operationIsCurrent(operation)) return;
      let updated = await appendOutgoingMessage(configured, draft, () => operationIsCurrent(operation), () => {
        appended = true;
        if (view.isVisible(operation)) view.clearOneOffSkills();
      });
      if (!updated || !operationIsCurrent(operation)) return;
      if (view.isVisible(operation)) view.showConversation(updated);
      if (generateReply && updated.default_provider && updated.default_model && !operation.stopRequested) {
        operation.initialMessageIds = updated.messages.map(message => message.id);
        operation.backendStarted = true;
        updated = await generate(updated.id);
        if (!operationIsCurrent(operation)) return;
        if (view.isVisible(operation)) view.showConversation(updated);
      }
      await showResult(operation, updated);
    } catch (error) {
      if (operationIsCurrent(operation) && !appended && view.isVisible(operation)) view.restoreDraft(draft);
      await replyFailed(operation, error);
    } finally { await finish(operation); }
  }

  async function generateFor(target: Conversation) {
    if (!context.allowExternal(target)) return;
    const operation = beginOperation(target.id, "reply", target.encrypted);
    if (!operation) return;
    view.clearToolActivity(target.id);
    operation.initialMessageIds = target.messages.map(message => message.id);
    try {
      const configured = await context.saveStored(target);
      if (configured.id !== operation.conversationId) renameOperation(operation, configured.id);
      if (!operationIsCurrent(operation) || operation.stopRequested) return;
      operation.backendStarted = true;
      await showResult(operation, await generate(configured.id));
    } catch (error) { await replyFailed(operation, error); }
    finally { await finish(operation); }
  }

  async function continueResponse(message: Message) {
    if (!conversation || busy || operationFor(conversation.id) || !context.allowExternal(conversation)) return;
    const operation = beginOperation(conversation.id, "reply", conversation.encrypted);
    if (!operation) return;
    view.clearToolActivity(conversation.id);
    operation.continuationMessageId = message.id;
    operation.continuationContent = message.content;
    operation.continuationReasoning = message.reasoning;
    try {
      const configured = await api.save(conversation);
      if (!operationIsCurrent(operation) || operation.stopRequested) return;
      operation.backendStarted = true;
      const updated = tools.files || tools.web
        ? await api.continueReply(configured.id, message.id, tools.files, tools.web)
        : await api.continueReply(configured.id, message.id);
      await showResult(operation, updated);
    } catch (error) { await replyFailed(operation, error); }
    finally { await finish(operation); }
  }

  async function compact(options: { ids: string[]; providerId: string | null; model: string | null | undefined; ready: boolean }) {
    if (!conversation || busy || operationFor(conversation.id) || options.ids.length < 2
      || !options.providerId || !options.model || !options.ready || !context.allowExternal(conversation, options.providerId)) return;
    const ids = [...options.ids];
    const operation = beginOperation(conversation.id, "compact", conversation.encrypted);
    if (!operation) return;
    operation.compactSelection = ids;
    operation.providerId = options.providerId;
    operation.model = options.model;
    try {
      const configured = await api.save(conversation);
      if (!operationIsCurrent(operation)) return;
      if (view.isVisible(operation)) view.showConversation(withPreferredThinkingMode(configured));
      if (operation.stopRequested) return;
      operation.backendStarted = true;
      const updated = await api.compact(conversation.id, ids, options.providerId, options.model);
      if (!operationIsCurrent(operation)) return;
      if (view.isVisible(operation)) view.resetCompact();
      await showResult(operation, updated);
    } catch (error) { await replyFailed(operation, error); }
    finally { await finish(operation); }
  }

  async function stop() {
    const operation = operationFor(view.activeId());
    if (!operation) return;
    operation.stopRequested = true;
    if (operation.backendStarted) await api.stop(operation.backendId);
  }

  return { send, generateFor, continueResponse, compact, stop };
}
