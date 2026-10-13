import { useEffect, useRef } from "react";

export const noticeDurationMs = 4000;

export function useNoticeTimeout(notice: unknown, dismiss: () => void, persistent = false) {
  const dismissRef = useRef(dismiss);
  dismissRef.current = dismiss;

  useEffect(() => {
    if (!notice || persistent) return;
    const timer = window.setTimeout(() => dismissRef.current(), noticeDurationMs);
    return () => window.clearTimeout(timer);
  }, [notice, persistent]);
}
