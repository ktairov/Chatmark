import { useCallback, useEffect, useRef, useState } from "react";
import { api, type TaskView } from "../api";

// Keep polling independent of render-time callbacks while retaining the last
// accepted snapshot across explicit refreshes of the same workspace.
export function useScheduledTaskPolling(
  root: string | undefined,
  onUpdate: (next: TaskView[], previous: TaskView[]) => void,
  onError: (error: unknown) => void,
) {
  const [tasks, setTasks] = useState<TaskView[]>([]);
  const [revision, setRevision] = useState(0);
  const history = useRef<{ root: string; tasks: TaskView[] } | null>(null);
  const callbacks = useRef({ onUpdate, onError });
  callbacks.current = { onUpdate, onError };
  const refreshTasks = useCallback(() => setRevision(value => value + 1), []);

  useEffect(() => {
    if (!root) return;
    let cancelled = false;
    let fetching = false;
    const poll = async () => {
      if (fetching) return;
      fetching = true;
      try {
        const next = await api.tasks();
        if (cancelled) return;
        const previous = history.current;
        if (previous?.root === root) callbacks.current.onUpdate(next, previous.tasks);
        history.current = { root, tasks: next };
        setTasks(next);
      } catch (error) {
        if (!cancelled) callbacks.current.onError(error);
      } finally {
        fetching = false;
      }
    };
    if (history.current?.root !== root) setTasks([]);
    void poll();
    const interval = window.setInterval(() => void poll(), 30_000);
    window.addEventListener("focus", poll);
    return () => {
      cancelled = true;
      window.clearInterval(interval);
      window.removeEventListener("focus", poll);
    };
  }, [root, revision]);

  return { tasks, refreshTasks };
}
