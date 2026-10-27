import { useState } from "react";
import { RotateCcw, X } from "lucide-react";
import { bindingActions, bindingError, bindingFromEvent, displayBinding, effectiveBinding, isComposerBinding, type Keybindings } from "./keybindings";
import "./keybinding-settings.css";

export function KeybindingSettings({ value = {}, onChange }: { value?: Keybindings; onChange: (value: Keybindings) => void }) {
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
  const actions = bindingActions.filter(action => `${action.label} ${action.group} ${displayBinding(effectiveBinding(action.id,value))}`.toLowerCase().includes(query.toLowerCase()));
  return <div className="keybinding-settings">
    <div className="settings-title section-title"><div><h3>Keybindings</h3><p>Click a shortcut and press its keys. Escape cancels recording.</p></div><button className="settings-header-action" onClick={()=>{onChange({});setRecording(null);setError("")}}>Restore defaults</button></div>
    <input aria-label="Search keybindings" placeholder="Search commands…" value={query} onChange={event=>setQuery(event.target.value)}/>
    {error&&<p className="keybinding-error" role="alert">{error}</p>}
    {[...new Set(actions.map(action=>action.group))].map(group=><section key={group}><h4>{group}</h4>{actions.filter(action=>action.group===group).map(action=><div className="keybinding-row" key={action.id}>
      <span>{action.label}</span><button className={`keybinding-record ${recording===action.id?"recording":""}`} aria-label={`Change shortcut for ${action.label}`} aria-pressed={recording===action.id} onBlur={()=>setRecording(current=>current===action.id?null:current)} onClick={event=>{event.currentTarget.focus({preventScroll:true});setRecording(action.id);setError("")}} onKeyDown={event=>{
        if(recording!==action.id)return;
        if(event.key==="Tab"){setRecording(null);return}
        event.preventDefault();event.stopPropagation();
        if(event.key==="Escape"){setRecording(null);setError("");return}
        if(["Meta","Control","Alt","Shift"].includes(event.key))return;
        const shortcut=bindingFromEvent(event.nativeEvent,isComposerBinding(action.id));
        if(shortcut)update(action.id,shortcut);else setError(isComposerBinding(action.id)?"Use Enter, Shift Enter, or Cmd/Ctrl with a supported key.":"Use Cmd/Ctrl with a supported key.");
      }}><kbd>{recording===action.id?"Press shortcut…":displayBinding(effectiveBinding(action.id,value))}</kbd></button>
      <button className="icon" aria-label={`Disable shortcut for ${action.label}`} disabled={!effectiveBinding(action.id,value)} onClick={()=>update(action.id,"")}><X/></button>
      <button className="icon" aria-label={`Reset shortcut for ${action.label}`} disabled={value[action.id]===undefined} onClick={()=>update(action.id,null)}><RotateCcw/></button>
    </div>)}</section>)}
    {!actions.length&&<p>No matching commands.</p>}
    <p className="keybinding-note">Changes apply with Save settings. Composer actions also accept Enter or Shift Enter. Standard editing and window shortcuts stay reserved. Escape, picker arrows/Enter, / and @ remain fixed; editing a message uses Cmd/Ctrl Enter.</p>
  </div>;
}
