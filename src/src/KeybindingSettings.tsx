import { useI18n } from "./i18n";
import { useState } from "react";
import { RotateCcw, X } from "lucide-react";
import { bindingActions, bindingError, bindingFromEvent, displayBinding, effectiveBinding, isComposerBinding, type Keybindings } from "./keybindings";
import "./keybinding-settings.css";

export function KeybindingSettings({ value = {}, onChange }: { value?: Keybindings; onChange: (value: Keybindings) => void }) {
  const {t}=useI18n();
  const [query, setQuery] = useState("");
  const [recording, setRecording] = useState<string | null>(null);
  const [error, setError] = useState("");
  const update = (id: string, shortcut: string | null) => {
    const next = {...value};
    if (shortcut === null) delete next[id]; else next[id] = shortcut;
    const problem = bindingError(next);
    if (problem) { setError(problem); return; }
    onChange(next); setError(""); setRecording(null);
  };
  const actions = bindingActions.filter(action => `${action.label} ${t(action.label)} ${action.group} ${t(action.group)} ${displayBinding(effectiveBinding(action.id,value))}`.toLowerCase().includes(query.toLowerCase()));
  return <div className="keybinding-settings">
    <div className="settings-title section-title"><div><h3>{t("Keybindings")}</h3><p>{t("Click a shortcut and press its keys. Escape cancels recording.")}</p></div><button className="settings-header-action" onClick={()=>{onChange({});setRecording(null);setError("")}}>{t("Restore defaults")}</button></div>
    <input aria-label={t("Search keybindings")} placeholder={t("Search commands…")} value={query} onChange={event=>setQuery(event.target.value)}/>
    {error && <p className="keybinding-error" role="alert">{t(error)}</p>}
    {[...new Set(actions.map(action=>action.group))].map(group=><section key={group}><h4>{t(group)}</h4>{actions.filter(action=>action.group===group).map(action=><div className="keybinding-row" key={action.id}>
      <span>{t(action.label)}</span><button className={`keybinding-record ${recording===action.id?"recording":""}`} aria-label={t("Change shortcut for {value0}",{value0:t(action.label)})} aria-pressed={recording===action.id} onBlur={()=>setRecording(current=>current===action.id?null:current)} onClick={event=>{event.currentTarget.focus({preventScroll:true});setRecording(action.id);setError("")}} onKeyDown={event=>{
        if(recording!==action.id)return;
        if(event.key==="Tab"){setRecording(null);return}
        event.preventDefault();event.stopPropagation();
        if(event.key==="Escape"){setRecording(null);setError("");return}
        if(["Meta","Control","Alt","Shift"].includes(event.key))return;
        const shortcut=bindingFromEvent(event.nativeEvent,isComposerBinding(action.id));
        if(shortcut)update(action.id,shortcut);else setError(isComposerBinding(action.id)?"Use Enter, Shift Enter, or Cmd/Ctrl with a supported key.":"Use Cmd/Ctrl with a supported key.");
      }}><kbd>{recording===action.id ? t("Press shortcut…") : displayBinding(effectiveBinding(action.id,value))}</kbd></button>
      <button className="icon" aria-label={t("Disable shortcut for {value0}",{value0:t(action.label)})} disabled={!effectiveBinding(action.id,value)} onClick={()=>update(action.id,"")}><X/></button>
      <button className="icon" aria-label={t("Reset shortcut for {value0}",{value0:t(action.label)})} disabled={value[action.id]===undefined} onClick={()=>update(action.id,null)}><RotateCcw/></button>
    </div>)}</section>)}
    {!actions.length && <p>{t("No matching commands.")}</p>}
    <p className="keybinding-note">{t("Changes apply with Save settings. Composer actions also accept Enter or Shift Enter. Standard editing and window shortcuts stay reserved. Escape, picker arrows/Enter, / and @ remain fixed; editing a message uses Cmd/Ctrl Enter.")}</p>
  </div>;
}
