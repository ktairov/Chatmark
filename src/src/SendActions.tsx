import { useI18n } from "./i18n";
import { useEffect, useRef, useState } from "react";
import { Check, ChevronUp, RotateCcw, Send, Sparkles, Square } from "lucide-react";
import "./send-actions.css";

export type SendAction = "send" | "send-only" | "continue";

export function SendActions({ action, generating, busy, canGenerate = true, hasDraft, canContinue, pendingResponse, onActionChange, onActivate, onStop }: {
  action: SendAction;
  generating: boolean;
  busy: boolean;
  canGenerate?: boolean;
  hasDraft: boolean;
  canContinue: boolean;
  pendingResponse: boolean;
  onActionChange: (action: SendAction) => void;
  onActivate: () => void;
  onStop: () => void;
}) {
  const {t}=useI18n();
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
  const choose = (next: SendAction) => { onActionChange(next); setOpen(false); };
  const label = t(action === "send" ? "Send" : action === "send-only" ? "Add to chat" : "Continue reply");
  const disabled = busy || (action !== "send-only" && !canGenerate) || (action === "continue" ? !canContinue : !hasDraft);
  return <div className={`send-actions ${!generating && disabled ? "send-actions-disabled" : ""}`} ref={root}>
    <button type="button" className="send send-primary" aria-label={generating ? t("Stop generation") : label} title={generating ? t("Stop generation") : label} disabled={!generating && disabled} onClick={generating ? onStop : onActivate}>{generating ? <Square/> : action === "send" || (action === "continue" && pendingResponse) ? <Sparkles/> : action === "send-only" ? <Send/> : <RotateCcw/>}<span>{generating ? t("Stop") : label}</span></button>
    {!generating && <button type="button" className="send send-dropdown" aria-label={t("Send options")} aria-haspopup="menu" aria-expanded={open} title={t("Send options")} disabled={busy} onClick={() => setOpen(value => !value)}><ChevronUp/></button>}
    {open && <div className="send-actions-menu" role="menu" aria-label={t("Send options")}>
      <button type="button" role="menuitemradio" aria-checked={action === "send"} onClick={() => choose("send")}><span><strong>{t("Send")}</strong><small>{t("Send the message and get a response")}</small></span>{action === "send" && <Check/>}</button>
      <button type="button" role="menuitemradio" aria-checked={action === "send-only"} onClick={() => choose("send-only")}><span><strong>{t("Add to chat")}</strong><small>{t("Save the message without running the model")}</small></span>{action === "send-only" && <Check/>}</button>
      <button type="button" role="menuitemradio" aria-checked={action === "continue"} onClick={() => choose("continue")}><span><strong>{t("Continue reply")}</strong><small>{pendingResponse ? t("Generate a reply to the last message") : t("Extend the latest model response")}</small></span>{action === "continue" && <Check/>}</button>
    </div>}
  </div>;
}
