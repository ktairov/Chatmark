import { useEffect, useRef, useState, type MutableRefObject } from "react";
import { api, events } from "../api";

export type GenerationOperation = {
  workspace: number;
  conversationId: string;
  generation: number;
  backendId: string;
  backendStarted: boolean;
  stopRequested: boolean;
};

export function useGenerationOperation(
  workspaceVersion: MutableRefObject<number>,
  activeId: MutableRefObject<string>,
  setBusy: (value: boolean) => void,
) {
  const [streamText, setStreamText] = useState("");
  const [streamReasoning, setStreamReasoning] = useState("");
  const [streamCharacters, setStreamCharacters] = useState(0);
  const streamStartedAt = useRef<number | null>(null);
  const [generatingId, setGeneratingId] = useState("");
  const [compacting, setCompacting] = useState(false);
  const sequence = useRef(0);
  const activeOperation = useRef<GenerationOperation | null>(null);

  const resetStreamMetrics = () => {
    setStreamCharacters(0);
    streamStartedAt.current = null;
  };
  const operationIsCurrent = (operation: GenerationOperation) =>
    activeOperation.current === operation &&
    operation.workspace === workspaceVersion.current &&
    operation.conversationId === activeId.current;
  const beginOperation = (conversationId: string, backendId = conversationId) => {
    const operation: GenerationOperation = {
      workspace: workspaceVersion.current,
      conversationId,
      generation: ++sequence.current,
      backendId,
      backendStarted: false,
      stopRequested: false,
    };
    activeOperation.current = operation;
    setBusy(true);
    return operation;
  };
  const invalidateOperation = () => {
    const previous = activeOperation.current;
    activeOperation.current = null;
    setGeneratingId("");
    setCompacting(false);
    setStreamText("");
    setStreamReasoning("");
    resetStreamMetrics();
    if (previous?.backendStarted) void api.stop(previous.backendId).catch(() => {});
  };
  const finishOperation = (operation: GenerationOperation) => {
    if (activeOperation.current !== operation || operation.workspace !== workspaceVersion.current) return;
    activeOperation.current = null;
    setGeneratingId("");
    setCompacting(false);
    setStreamText("");
    setStreamReasoning("");
    setBusy(false);
  };

  useEffect(() => {
    const unlisten = events.generationChunk(event => {
      const operation = activeOperation.current;
      if (!operation || operation.backendId !== event.conversation_id ||
        operation.workspace !== workspaceVersion.current || operation.conversationId !== activeId.current) return;
      if (streamStartedAt.current === null) streamStartedAt.current = performance.now();
      setStreamCharacters(value => value + [...event.delta].length);
      if (event.kind === "reasoning") setStreamReasoning(value => value + event.delta);
      else setStreamText(value => value + event.delta);
    });
    return () => { void unlisten.then(fn => fn()); };
  }, []);

  return {
    activeOperation, streamText, setStreamText, streamReasoning, setStreamReasoning,
    streamCharacters, streamStartedAt, generatingId, setGeneratingId, compacting, setCompacting,
    resetStreamMetrics, operationIsCurrent, beginOperation, invalidateOperation, finishOperation,
  };
}
