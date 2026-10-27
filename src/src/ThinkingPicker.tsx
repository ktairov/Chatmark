import { useI18n } from "./i18n";
import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { Check, ChevronUp } from "lucide-react";
import "./thinking-picker.css";

const modeLabel = (mode: string) => mode.charAt(0).toUpperCase() + mode.slice(1);

export function ThinkingPicker({ mode, modes, disabled = false, unavailableReason, onChange }: {
  mode: string;
  modes: string[];
  disabled?: boolean;
  unavailableReason?: string;
  onChange: (mode: string) => void;
}) {
  const {t}=useI18n();
  const [open, setOpen] = useState(false);
  const [highlighted, setHighlighted] = useState(0);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const visibleMode = mode;
  const canChoose = modes.length > 1 || !modes.includes(mode);

  useEffect(() => {
    if (disabled || !canChoose) setOpen(false);
  }, [disabled, canChoose]);

  useEffect(() => {
    if (!open) return;
    const closeOutside = (event: PointerEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", closeOutside);
    return () => document.removeEventListener("pointerdown", closeOutside);
  }, [open]);

  function openMenu() {
    setHighlighted(Math.max(0, modes.indexOf(visibleMode)));
    setOpen(true);
  }

  function choose(next: string) {
    onChange(next);
    setOpen(false);
    trigger.current?.focus();
  }

  function onKeyDown(event: KeyboardEvent) {
    if (event.key === "Escape" && open) {
      event.preventDefault();
      setOpen(false);
      trigger.current?.focus();
    } else if (event.target !== trigger.current || disabled || !canChoose) {
      return;
    } else if (event.key === "ArrowUp" || event.key === "ArrowDown") {
      event.preventDefault();
      if (!open) openMenu();
      else setHighlighted(index => (index + (event.key === "ArrowDown" ? 1 : -1) + modes.length) % modes.length);
    } else if (event.key === "Enter" && open) {
      event.preventDefault();
      choose(modes[highlighted]);
    }
  }

  return <div className="thinking-picker-wrap" ref={root} onKeyDown={onKeyDown}>
    <button ref={trigger} type="button" className="thinking-picker" aria-label={t("Thinking mode")} aria-haspopup="listbox" aria-expanded={open} title={unavailableReason} disabled={disabled || !canChoose} onClick={() => open ? setOpen(false) : openMenu()}>
      <span>{t("Thinking:")}{" "}{t(modeLabel(visibleMode))}</span><ChevronUp aria-hidden="true"/>
    </button>
    {open && <div className="model-picker-popover thinking-picker-popover" role="listbox" aria-label={t("Thinking modes")}>
      {modes.map((option, index) => <button key={option} type="button" role="option" aria-selected={option === visibleMode} className={`model-picker-option ${highlighted === index ? "highlighted" : ""}`} onMouseEnter={() => setHighlighted(index)} onClick={() => choose(option)}><span>{t(modeLabel(option))}</span>{option === visibleMode && <Check/>}</button>)}
    </div>}
  </div>;
}
