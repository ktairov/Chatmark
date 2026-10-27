import { useI18n } from "./i18n";
import { useState } from "react";
import { X } from "lucide-react";

export function ErrorToast({ message, dismiss }: { message: string; dismiss: () => void }) {
  const {t}=useI18n();
  const [expanded, setExpanded] = useState(false);

  return <div className={`toast error-toast${expanded ? " expanded" : ""}`} role="alert">
    <span className="error-toast-message">{t(message)}</span>
    <button type="button" className="error-toast-toggle" aria-expanded={expanded} onClick={() => setExpanded(value => !value)}>
      {expanded ? t("Less") : t("Details")}
    </button>
    <button type="button" className="icon" aria-label={t("Dismiss error")} onClick={dismiss}><X/></button>
  </div>;
}
