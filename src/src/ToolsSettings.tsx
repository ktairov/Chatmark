import { useI18n } from "./i18n";
import { Brain, Clock3, Code2, FileText, Globe2, KeyRound, Search } from "lucide-react";
import type { AppSettings, SettingsInput } from "./model";
import "./tools-settings.css";

export function ToolsSettings({draft,saved,onChange}:{draft:SettingsInput;saved:AppSettings;onChange:(next:SettingsInput)=>void}){
  const {t}=useI18n();
  const pendingKey=Boolean(draft.brave_search_key);
  const removingKey=Boolean(draft.remove_brave_search_key);
  const savedKey=saved.has_brave_search_key;
  const status=removingKey?"Removal pending":pendingKey?"New key pending":savedKey?"Key saved":"No key saved";
  return <>
    <div className="settings-title"><h3>{t("Tools")}</h3><p>{t("Give the model access to tools only when you enable them in a chat.")}</p></div>
    <section className="tools-settings-overview">
      <h3>{t("Available tools")}</h3>
      <p>{t("Use the globe button beside the message field to enable or disable all tools together. Tool calls appear under the assistant’s reply.")}</p>
      <div className="tools-settings-grid">
        <article className="tools-settings-card">
          <div className="tools-settings-card-heading"><Globe2 aria-hidden="true"/><div><h4>{t("Built-in tools")}</h4><span>{t("One switch · workspace, Python, and web")}</span></div></div>
          <ul>
            <li><FileText aria-hidden="true"/><span>{t("List, read, and search workspace files and conversations. Read PDF attachments as extracted text.")}</span></li>
            <li><FileText aria-hidden="true"/><span>{t("Create, replace, or delete files only in")}{" "}<code>{t("outputs/")}</code>.</span></li>
            <li><FileText aria-hidden="true"/><span>{t("Create an article from a conversation in a workspace folder, then open it or export Markdown. Articles are saved unencrypted.")}</span></li>
            <li><Code2 aria-hidden="true"/><span>{t("Run isolated Python for calculations and text processing.")}</span></li>
            <li><FileText aria-hidden="true"/><span>{t("Discover and load installed skills; read their references, assets and script source without executing scripts automatically.")}</span></li>
            <li><Brain aria-hidden="true"/><span>{t("Recall saved workspace or current-chat memory. Save, update or delete only on explicit request; manage entries in Memory settings. Encrypted chats cannot save plaintext memory.")}</span></li>
            <li><Globe2 aria-hidden="true"/><span>{t("Read public web pages and PDF text without a key. Scanned PDFs require OCR, which is not supported.")}</span></li>
            <li><Search aria-hidden="true"/><span>{t("Search the web with a Brave Search API key.")}</span></li>
          </ul>
        </article>
      </div>
      <p className="tools-settings-note"><Clock3 aria-hidden="true"/>{t("Current date and time are available whenever tools are enabled. Tool results are sent to the selected model.")}</p>
    </section>
    <section className="tools-settings-key">
      <div className="tools-settings-section-heading"><div><KeyRound aria-hidden="true"/><h3>{t("Brave Search")}</h3></div><span className={`tools-settings-key-status ${savedKey&&!removingKey&&!pendingKey?"configured":""}`}>{t(status)}</span></div>
      <p>{t("A key enables Web search. Reading a page does not need one.")}</p>
      {savedKey && <div className="tools-settings-saved-key"><div><span>{t("Saved key")}</span><code>{saved.brave_search_key_hint||"••••"}</code></div><button type="button" onClick={()=>onChange({...draft,brave_search_key:"",remove_brave_search_key:!removingKey})}>{removingKey ? t("Undo removal") : t("Remove key")}</button></div>}
      <label className="tools-settings-key-label"><span>{savedKey ? t("Replace API key") : t("API key")}</span><input type="password" autoComplete="off" value={draft.brave_search_key||""} placeholder={savedKey ? t("Paste a new key to replace the saved one") : t("Paste a Brave Search API key")} onChange={event=>onChange({...draft,brave_search_key:event.target.value,remove_brave_search_key:false})}/></label>
      {removingKey ? <p className="tools-settings-pending">{t("The saved key will be removed when you save settings.")}</p> : pendingKey ? <p className="tools-settings-pending">{t("The new key will be stored when you save settings.")}</p> : null}
      <p className="tools-settings-note">{t("The complete key is never shown here. It stays in local app settings and is excluded from settings export.")}</p>
    </section>
  </>;
}
