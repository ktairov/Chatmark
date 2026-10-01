import { useEffect, useRef, useState } from "react";
import { api } from "../api";
import type { ConversationMeta } from "../model";

export function useConversationSearch(
  query: string,
  workspace: string | undefined,
  onError: (error: unknown) => void,
) {
  const [result, setResult] = useState<{
    query: string;
    workspace: string;
    items: ConversationMeta[];
  } | null>(null);
  const errorHandler = useRef(onError);
  errorHandler.current = onError;
  useEffect(() => {
    let cancelled = false;
    if (!query.trim() || !workspace) return;
    const timer = window.setTimeout(() => {
      void api
        .search(query)
        .then((items) => {
          if (!cancelled) setResult({ query, workspace, items });
        })
        .catch((error) => {
          if (!cancelled) errorHandler.current(error);
        });
    }, 180);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [query, workspace]);
  return result?.query === query && result.workspace === workspace
    ? result.items
    : null;
}
