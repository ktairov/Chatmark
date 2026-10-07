import { useState } from "react";
import { X } from "lucide-react";

export function ErrorToast({ message, dismiss }: { message: string; dismiss: () => void }) {
  const [expanded, setExpanded] = useState(false);

  return <div className={`toast error-toast${expanded ? " expanded" : ""}`} role="alert">
    <span className="error-toast-message">{message}</span>
    <button type="button" className="error-toast-toggle" aria-expanded={expanded} onClick={() => setExpanded(value => !value)}>
      {expanded ? "Less" : "Details"}
    </button>
    <button type="button" className="icon" aria-label="Dismiss error" onClick={dismiss}><X/></button>
  </div>;
}
