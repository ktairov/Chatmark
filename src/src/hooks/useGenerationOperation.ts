import { useEffect, useRef, useState, type MutableRefObject } from "react";
import { api, events } from "../api";

export type GenerationOperation = {
  workspace: number;
  conversationId: string;
  backendId: string;
  kind: "reply" | "compact" | "preparing";
  encrypted: boolean;
  backendStarted: boolean;
  stopRequested: boolean;
  text: string;
  reasoning: string;
  status?: string;
  characters: number;
  startedAt: number | null;
  compactSelection?: string[];
  providerId?: string;
  model?: string;
  initialMessageIds?: string[];
  continuationMessageId?: string;
  toolMessageId?: string;
  continuationContent?: string;
  continuationReasoning?: string;
};

export function useGenerationOperation(
  workspaceVersion: MutableRefObject<number>,
  selectedId: string,
  activeId: MutableRefObject<string>,
) {
  const operations = useRef(new Map<string, GenerationOperation>());
  const [, update] = useState(0);
  const notify = () => update(value => value + 1);
  const operationFor = (id: string) => operations.current.get(id);
  const operationIsCurrent = (operation: GenerationOperation) =>
    operations.current.get(operation.conversationId) === operation &&
    operation.workspace === workspaceVersion.current;
  const operationIsVisible = (operation: GenerationOperation) =>
    operationIsCurrent(operation) && operation.conversationId === activeId.current;
  const beginOperation = (conversationId: string, kind: GenerationOperation["kind"] = "reply", encrypted = false) => {
    if (operations.current.has(conversationId)) return null;
    const operation: GenerationOperation = {
      workspace: workspaceVersion.current, conversationId,
      backendId: kind === "compact" ? `compact:${conversationId}` : conversationId,
      kind, encrypted, backendStarted: false, stopRequested: false,
      text: "", reasoning: "", characters: 0, startedAt: null,
    };
    operations.current.set(conversationId, operation);
    notify();
    return operation;
  };
  const renameOperation = (operation: GenerationOperation, conversationId: string) => {
    if (!operationIsCurrent(operation)) return;
    operations.current.delete(operation.conversationId);
    operation.conversationId = conversationId;
    operation.backendId = conversationId;
    operations.current.set(conversationId, operation);
    notify();
  };
  const invalidateOperation = () => {
    const previous = [...operations.current.values()];
    operations.current.clear();
    notify();
    for (const operation of previous) {
      operation.stopRequested = true;
      if (operation.backendStarted) void api.stop(operation.backendId).catch(() => {});
    }
  };
  const finishOperation = (operation: GenerationOperation) => {
    if (!operationIsCurrent(operation)) return;
    operations.current.delete(operation.conversationId);
    notify();
  };

  useEffect(() => {
    const unlisten = events.generationChunk(event => {
      const operation = [...operations.current.values()].find(value => value.backendId === event.conversation_id && value.workspace === workspaceVersion.current);
      if (!operation) return;
      if (event.kind === "status") {
        operation.status = event.delta;
        notify();
        return;
      }
      if (event.kind === "content-reset" || event.kind === "reasoning-reset") {
        if (event.kind === "content-reset") operation.text = event.delta;
        else operation.reasoning = event.delta;
        operation.characters = [...operation.text].length + [...operation.reasoning].length;
        if (operation.characters === 0) operation.startedAt = null;
        else if (operation.startedAt === null) operation.startedAt = performance.now();
        notify();
        return;
      }
      if (operation.startedAt === null && event.delta) operation.startedAt = performance.now();
      operation.characters += [...event.delta].length;
      if (event.kind === "reasoning") operation.reasoning += event.delta;
      else operation.text += event.delta;
      notify();
    });
    return () => { void unlisten.then(fn => fn()); };
  }, []);

  const selected = operations.current.get(selectedId);
  return {
    runningIds: new Set(operations.current.keys()), hasEncryptedOperation: [...operations.current.values()].some(operation=>operation.encrypted), operationFor,
    snapshotOperations: () => [...operations.current.values()],
    streamText: selected?.text || "", streamReasoning: selected?.reasoning || "",
    streamCharacters: selected?.characters || 0, streamStartedAt: selected?.startedAt ?? null,
    generatingId: selected?.kind === "reply" ? selected.conversationId : "",
    compacting: selected?.kind === "compact",
    operationIsCurrent, operationIsVisible, beginOperation, renameOperation,
    invalidateOperation, finishOperation,
  };
}
