import { useI18n } from "./i18n";
import { useEffect, useRef } from "react";
import "./keyboard-shortcuts.css";
import { bindingActions, displayBinding, effectiveBinding, type Keybindings } from "./keybindings";

const fixedShortcuts = [
  ["Choose a skill", "/, then ↑ / ↓ and Enter"], ["Reference a conversation or message", "@, then ↑ / ↓ and Enter"],
  ["Dismiss a popup", "Escape"],
];

export function KeyboardShortcutsDialog({ onClose, keybindings = {} }: { onClose: () => void; keybindings?:Keybindings }) {
  const {t}=useI18n();
  const shortcuts=[...bindingActions.filter(action=>effectiveBinding(action.id,keybindings)).map(action=>[action.label,displayBinding(effectiveBinding(action.id,keybindings))]),...fixedShortcuts];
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
    <section className="path-modal shortcut-dialog" role="dialog" aria-modal="true" aria-label={t("Keyboard shortcuts")}>
      <h3>{t("Keyboard shortcuts")}</h3>
      <dl className="keyboard-shortcuts">{shortcuts.map(([name, key]) => <div key={name}><dt>{t(name)}</dt><dd><kbd>{t(key)}</kbd></dd></div>)}</dl>
      <p>{t("Edit shortcuts in Settings → Keybindings. Menu actions depend on the current conversation or selected task.")}</p>
      <div className="modal-actions"><button ref={close} onClick={onClose}>{t("Close")}</button></div>
    </section>
  </div>;
}
