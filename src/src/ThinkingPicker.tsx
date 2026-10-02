import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { Check, ChevronUp } from "lucide-react";
import "./thinking-picker.css";

const modes = ["off", "low", "medium", "high", "maximum"] as const;

export function ThinkingPicker({ mode, available, unavailableReason, onChange }: {
  mode: string;
  available: boolean;
  unavailableReason?: string;
  onChange: (mode: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [highlighted, setHighlighted] = useState(0);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const visibleMode = available ? mode : "off";

  useEffect(() => {
    if (!available) setOpen(false);
  }, [available]);

  useEffect(() => {
    if (!open) return;
    const closeOutside = (event: PointerEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", closeOutside);
    return () => document.removeEventListener("pointerdown", closeOutside);
  }, [open]);

  function openMenu() {
    setHighlighted(Math.max(0, modes.indexOf(visibleMode as typeof modes[number])));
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
    } else if (event.target !== trigger.current || !available) {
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
    <button ref={trigger} type="button" className="thinking-picker" aria-label="Thinking mode" aria-haspopup="listbox" aria-expanded={open} title={unavailableReason} disabled={!available} onClick={() => open ? setOpen(false) : openMenu()}>
      <span>Thinking: {visibleMode}</span><ChevronUp aria-hidden="true"/>
    </button>
    {open && <div className="model-picker-popover thinking-picker-popover" role="listbox" aria-label="Thinking modes">
      {modes.map((option, index) => <button key={option} type="button" role="option" aria-selected={option === visibleMode} className={`model-picker-option ${highlighted === index ? "highlighted" : ""}`} onMouseEnter={() => setHighlighted(index)} onClick={() => choose(option)}><span>{option}</span>{option === visibleMode && <Check/>}</button>)}
    </div>}
  </div>;
}
