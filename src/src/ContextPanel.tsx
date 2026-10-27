import { useI18n } from "./i18n";
import { useEffect, useState } from "react";
import { RefreshCw, X } from "lucide-react";
import { api, type ModelContext, type Skill } from "./api";
import { estimatedTokens, type Conversation, type Provider } from "./model";
import "./context-panel.css";

export function ContextPanel({ conversation, provider, skills=[], generationActive, close, toggleMessage, persist }: {
  conversation: Conversation;
  provider?: Provider;
  skills?: Skill[];
  generationActive: boolean;
  close: () => void;
  toggleMessage: (id: string) => void;
  persist: (conversation: Conversation) => void;
}) {
  const {t,locale}=useI18n();
  const [discovered, setDiscovered] = useState<ModelContext | null>(null);
  const [refresh, setRefresh] = useState(0);
  const [loading, setLoading] = useState(false);
  const model = conversation.default_model;
  const ollama = provider?.kind === "ollama";

  useEffect(() => {
    let cancelled = false;
    setDiscovered(null);
    setLoading(false);
    if (!ollama || !provider?.id || !model) return;
    setLoading(true);
    void api.modelContext(provider.id, model)
      .then(result => { if (!cancelled) setDiscovered(result); })
      .catch(() => { if (!cancelled) setDiscovered(null); })
      .finally(() => { if (!cancelled) setLoading(false); });
    return () => { cancelled = true; };
  }, [provider?.id, model, ollama, generationActive, refresh]);

  const manual = model ? provider?.context_windows?.[model] : undefined;
  const allocated = discovered?.allocated_context;
  const limit = allocated || manual || null;
  const activeSkills = [...new Set([...(conversation.context.skill_ids||[]), ...(conversation.messages.filter(message=>message.role==="user"&&message.state==="active").at(-1)?.skill_ids||[])])];
  const skillTokens = Math.ceil(activeSkills.reduce((sum,id)=>sum+(skills.find(skill=>skill.id===id)?.content.length||0),0)/4);
  const estimate = estimatedTokens(conversation)+skillTokens;
  const source = t(allocated ? "allocated by Ollama" : manual ? "manual setting" : "unknown");

  return <aside className="context-panel">
    <header><div><strong>{t("Model context")}</strong><span>{t("Preview and exclusions")}</span></div><button className="icon" aria-label={t("Close context")} onClick={close}><X/></button></header>
    <div className="context-stat"><span>{t("Estimated context")}</span><strong>{estimate.toLocaleString(locale)}{limit ? ` / ${limit.toLocaleString(locale)}` : ""}</strong></div>
    {!!activeSkills.length && <div className="context-limit-source">{t("Skills:")}{" "}{activeSkills.map(id=>skills.find(skill=>skill.id===id&&!skill.error)?.name||id).join(", ")} · ~{skillTokens.toLocaleString(locale)}{" "}{t("tokens")}</div>}
    <div className="context-limit-source">{loading ? t("Checking Ollama…") : t("Context window: {value0}",{value0:source})}
      {ollama && <button type="button" title={t("Refresh Ollama context")} aria-label={t("Refresh context")} onClick={() => setRefresh(value => value + 1)}><RefreshCw/></button>}
    </div>
    {limit ? <progress value={estimate} max={limit}/> : <p className="context-unknown">{t("Set a context window for this model in Provider settings to show usage.")}</p>}
    {discovered?.model_limit && <p className="context-capability">{t("Model capability: up to")}{" "}{discovered.model_limit.toLocaleString(locale)}{" "}{t("tokens. This is not the allocated window.")}</p>}
    {limit && estimate > limit * 0.8 && <p className="warning">{t("Context is nearing the available window. Select an older continuous range and run Compact.")}</p>}
    <div className="context-options"><label><input type="checkbox" checked={conversation.context.include_system_prompt} onChange={event => persist({...conversation, context:{...conversation.context,include_system_prompt:event.target.checked}})}/>{t("System prompt")}</label><label><input type="checkbox" checked={conversation.context.include_summaries} onChange={event => persist({...conversation, context:{...conversation.context,include_summaries:event.target.checked}})}/>{t("Summaries")}</label></div>
    <div className="context-items">{conversation.context.include_system_prompt && conversation.system_prompt && <div><b>{t("System")}</b><p>{conversation.system_prompt}</p></div>}{conversation.messages.filter(message => message.state === "active" && message.role !== "note").map(message => { const excluded = conversation.context.excluded_message_ids.includes(message.id); return <div key={message.id} className={excluded ? "excluded" : ""} onClick={() => toggleMessage(message.id)}><b>{t(message.role)} · {excluded ? t("excluded") : t("included")}</b><p>{message.content.slice(0, 180)}</p></div>; })}</div>
  </aside>;
}
