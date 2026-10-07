import { useState } from "react";
import { GitBranch } from "lucide-react";
import { api } from "./api";
import type { ConversationMeta } from "./model";
import "./branch-source.css";

export function BranchSource({ branch, parent, openParent }: {
  branch: ConversationMeta;
  parent?: ConversationMeta;
  openParent: (parent: ConversationMeta, messageId: string | null) => void;
}) {
  const [message, setMessage] = useState<string | null>(null);
  const [lookupAttempted, setLookupAttempted] = useState(false);
  const [locked, setLocked] = useState(false);

  async function loadForkMessage() {
    if (lookupAttempted || !branch.forked_from_message_id) return;
    setLookupAttempted(true);
    try {
      const loaded = await api.load(branch.id);
      const origin = loaded.messages.find(item => item.id === branch.forked_from_message_id);
      setMessage(origin?.content.replace(/\s+/g, " ").trim().slice(0, 180) || null);
      setLocked(false);
    } catch {
      setLookupAttempted(false);
      setLocked(branch.encrypted);
    }
  }

  const source = parent ? `From “${parent.title}”` : "Parent conversation unavailable";
  const tooltip = message
    ? `${source} · after message: ${message}`
    : locked ? `${source} · unlock the branch to see the source message`
      : branch.forked_from_message_id ? `${source} · hover to see the source message` : source;
  const contents = <><GitBranch aria-hidden="true"/><span>{source}</span></>;
  return parent
    ? <button className="branch-source" type="button" aria-label={`Open parent conversation: ${parent.title}`} title={tooltip}
        onMouseEnter={() => void loadForkMessage()} onFocus={() => void loadForkMessage()}
        onPointerDown={event => event.stopPropagation()}
        onClick={event => { event.stopPropagation(); openParent(parent, branch.forked_from_message_id ?? null); }}>{contents}</button>
    : <span className="branch-source unavailable" title={tooltip} onMouseEnter={() => void loadForkMessage()}>{contents}</span>;
}
