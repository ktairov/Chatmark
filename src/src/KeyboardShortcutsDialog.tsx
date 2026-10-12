import { useEffect, useRef } from "react";
import "./keyboard-shortcuts.css";

const shortcuts = [
  ["New conversation", "⌘ N"], ["Open workspace", "⌘ O"], ["Settings", "⌘ ,"],
  ["Search conversations", "⌘ K"], ["Show / hide sidebar", "⌘ B"],
  ["Archive / restore conversation", "⌘ ⇧ A"], ["Run selected composer action", "⌘ Enter"],
  ["Choose a skill", "/, then ↑ / ↓ and Enter"], ["Reference a conversation or message", "@, then ↑ / ↓ and Enter"],
  ["Dismiss a popup", "Escape"], ["Quit", "⌘ Q"],
];

export function KeyboardShortcutsDialog({ onClose }: { onClose: () => void }) {
  const close = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    close.current?.focus();
    const key = (event: KeyboardEvent) => {
      if (event.key === "Escape") { event.preventDefault(); onClose(); }
      if (event.key === "Tab") { event.preventDefault(); close.current?.focus(); }
    };
    window.addEventListener("keydown", key);
    return () => { window.removeEventListener("keydown", key); previous?.focus(); };
  }, [onClose]);
  return <div className="modal-backdrop" onMouseDown={event => { if (event.target === event.currentTarget) onClose(); }}>
    <section className="path-modal" role="dialog" aria-modal="true" aria-label="Keyboard shortcuts">
      <h3>Keyboard shortcuts</h3>
      <dl className="keyboard-shortcuts">{shortcuts.map(([name, key]) => <div key={name}><dt>{name}</dt><dd><kbd>{key}</kbd></dd></div>)}</dl>
      <p>Use Ctrl instead of ⌘ on Windows and Linux. Menu actions depend on the current conversation or selected task.</p>
      <div className="modal-actions"><button ref={close} onClick={onClose}>Close</button></div>
    </section>
  </div>;
}
