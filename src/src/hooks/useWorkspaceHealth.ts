import { useEffect, useRef } from "react";
import { api } from "../api";

export function useWorkspaceHealth(root: string | undefined, unavailable: () => void) {
  const callback = useRef(unavailable);
  const currentRoot = useRef(root);
  callback.current = unavailable;
  currentRoot.current = root;
  useEffect(() => {
    if (!root) return;
    let cancelled = false;
    let checking = false;
    const check = async () => {
      if (checking) return;
      checking = true;
      try {
        if (!await api.workspaceStatus(root) && !cancelled && currentRoot.current === root) callback.current();
      } catch { /* Transport errors do not prove that the folder disappeared. */ }
      finally { checking = false; }
    };
    void check();
    const timer = window.setInterval(() => void check(), 3000);
    window.addEventListener("focus", check);
    return () => { cancelled = true; window.clearInterval(timer); window.removeEventListener("focus", check); };
  }, [root]);
}
