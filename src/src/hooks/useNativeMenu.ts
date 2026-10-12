import { useEffect, useRef } from "react";
import { api } from "../api";
import type { NativeMenuState } from "../appMenu";

export function useNativeMenu(state: NativeMenuState, onError: (error: unknown) => void) {
  const snapshot = JSON.stringify(state);
  const queue = useRef(Promise.resolve());
  useEffect(() => {
    let cancelled = false;
    queue.current = queue.current.then(async () => {
      if (cancelled) return;
      try { await api.updateMenu(JSON.parse(snapshot)); }
      catch (error) { if (!cancelled) onError(error); }
    });
    return () => { cancelled = true; };
  }, [snapshot, onError]);
}
