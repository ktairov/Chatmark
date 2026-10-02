import { useEffect, useRef, useState } from "react";
import { ChevronUp, Send, Square } from "lucide-react";
import "./send-actions.css";

export function SendActions({ generating, busy, hasDraft, canContinue, pendingResponse, onSend, onSendOnly, onContinue, onStop }: {
  generating: boolean;
  busy: boolean;
  hasDraft: boolean;
  canContinue: boolean;
  pendingResponse: boolean;
  onSend: () => void;
  onSendOnly: () => void;
  onContinue: () => void;
  onStop: () => void;
}) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const closeOutside = (event: PointerEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    const closeEscape = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    document.addEventListener("pointerdown", closeOutside);
    document.addEventListener("keydown", closeEscape);
    return () => {
      document.removeEventListener("pointerdown", closeOutside);
      document.removeEventListener("keydown", closeEscape);
    };
  }, [open]);
  useEffect(() => { if (generating || busy) setOpen(false); }, [generating, busy]);
  const choose = (action: () => void) => { setOpen(false); action(); };
  return <div className="send-actions" ref={root}>
    <button type="button" className="send send-primary" aria-label={generating ? "Stop generation" : "Send and generate response"} title={generating ? "Stop generation" : "Send and generate response"} disabled={!generating && (busy || !hasDraft)} onClick={generating ? onStop : onSend}>{generating ? <Square/> : <Send/>}</button>
    {!generating && <button type="button" className="send send-dropdown" aria-label="Send options" aria-haspopup="menu" aria-expanded={open} title="Send options" disabled={busy} onClick={() => setOpen(value => !value)}><ChevronUp/></button>}
    {open && <div className="send-actions-menu" role="menu" aria-label="Send options">
      <button type="button" role="menuitem" disabled={!hasDraft} onClick={() => choose(onSend)}><strong>Send and generate</strong><small>Send the message and get a response</small></button>
      <button type="button" role="menuitem" disabled={!hasDraft} onClick={() => choose(onSendOnly)}><strong>Send only</strong><small>Save the message without running the model</small></button>
      <button type="button" role="menuitem" disabled={!canContinue} onClick={() => choose(onContinue)}><strong>{pendingResponse ? "Generate pending response" : "Continue response"}</strong><small>{pendingResponse ? "Respond to the last message" : "Extend the latest model response"}</small></button>
    </div>}
  </div>;
}
