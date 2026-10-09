import { Clock3, Code2, FileText, Globe2, KeyRound, Search, Wrench } from "lucide-react";
import type { AppSettings, SettingsInput } from "./model";
import "./tools-settings.css";

export function ToolsSettings({draft,saved,onChange}:{draft:SettingsInput;saved:AppSettings;onChange:(next:SettingsInput)=>void}){
  const pendingKey=Boolean(draft.brave_search_key);
  const removingKey=Boolean(draft.remove_brave_search_key);
  const savedKey=saved.has_brave_search_key;
  const status=removingKey?"Removal pending":pendingKey?"New key pending":savedKey?"Key saved":"No key saved";
  return <>
    <div className="settings-title"><h3>Tools</h3><p>Give the model access to tools only when you enable them in a chat.</p></div>
    <section className="tools-settings-overview">
      <h3>Available tools</h3>
      <p>Use the wrench and globe buttons beside the message field. Tool calls appear under the assistant’s reply.</p>
      <div className="tools-settings-grid">
        <article className="tools-settings-card">
          <div className="tools-settings-card-heading"><Wrench aria-hidden="true"/><div><h4>Workspace tools</h4><span>Wrench button · no API key</span></div></div>
          <ul>
            <li><FileText aria-hidden="true"/><span>List, read, and search workspace files and conversations.</span></li>
            <li><FileText aria-hidden="true"/><span>Create, replace, or delete files only in <code>outputs/</code>.</span></li>
            <li><Code2 aria-hidden="true"/><span>Run isolated Python for calculations and text processing.</span></li>
          </ul>
        </article>
        <article className="tools-settings-card">
          <div className="tools-settings-card-heading"><Globe2 aria-hidden="true"/><div><h4>Web tools</h4><span>Globe button</span></div></div>
          <ul>
            <li><FileText aria-hidden="true"/><span>Read public web pages as Markdown without a key.</span></li>
            <li><Search aria-hidden="true"/><span>Search the web with a Brave Search API key.</span></li>
          </ul>
        </article>
      </div>
      <p className="tools-settings-note"><Clock3 aria-hidden="true"/>Current date and time are available with either button. Tool results are sent to the selected model.</p>
    </section>
    <section className="tools-settings-key">
      <div className="tools-settings-section-heading"><div><KeyRound aria-hidden="true"/><h3>Brave Search</h3></div><span className={`tools-settings-key-status ${savedKey&&!removingKey&&!pendingKey?"configured":""}`}>{status}</span></div>
      <p>A key enables Web search. Reading a page does not need one.</p>
      {savedKey&&<div className="tools-settings-saved-key"><div><span>Saved key</span><code>{saved.brave_search_key_hint||"••••"}</code></div><button type="button" onClick={()=>onChange({...draft,brave_search_key:"",remove_brave_search_key:!removingKey})}>{removingKey?"Undo removal":"Remove key"}</button></div>}
      <label className="tools-settings-key-label"><span>{savedKey?"Replace API key":"API key"}</span><input type="password" autoComplete="off" value={draft.brave_search_key||""} placeholder={savedKey?"Paste a new key to replace the saved one":"Paste a Brave Search API key"} onChange={event=>onChange({...draft,brave_search_key:event.target.value,remove_brave_search_key:false})}/></label>
      {removingKey?<p className="tools-settings-pending">The saved key will be removed when you save settings.</p>:pendingKey?<p className="tools-settings-pending">The new key will be stored when you save settings.</p>:null}
      <p className="tools-settings-note">The complete key is never shown here. It stays in local app settings and is excluded from settings export.</p>
    </section>
  </>;
}
