import { useI18n } from "./i18n";
import { useEffect, useState } from "react";
import { FolderOpen, RefreshCw } from "lucide-react";
import { api, type Skill } from "./api";
import { errorMessage } from "./model";
import "./skills.css";

export function SkillSettings({ onChanged }: { onChanged: () => void }) {
  const {t}=useI18n();
  const [skills, setSkills] = useState<Skill[]>([]);
  const [defaults, setDefaults] = useState<string[]>([]);
  const [selected, setSelected] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const refresh = async () => {
    setBusy(true);
    try {
      const [next, selectedDefaults] = await Promise.all([api.skills(), api.defaultSkills()]);
      setSkills(next);
      setDefaults(selectedDefaults);
      setError("");
      onChanged();
    } catch (cause) { setError(errorMessage(cause)); }
    finally { setBusy(false); }
  };
  useEffect(() => {
    void refresh();
    const reload = () => { void refresh(); };
    window.addEventListener("focus", reload);
    return () => window.removeEventListener("focus", reload);
  }, []);

  const toggleDefault = async (id: string) => {
    setError("");
    try {
      const next = defaults.includes(id) ? defaults.filter(value => value !== id) : [...defaults, id];
      setDefaults(await api.setDefaultSkills(next));
      onChanged();
    } catch (cause) { setError(errorMessage(cause)); }
  };
  const openFolder = async () => {
    setError("");
    try { await api.openSkillsFolder(); }
    catch (cause) { setError(errorMessage(cause)); }
  };
  const chosen = skills.find(skill => skill.id === selected);
  const missingDefaults = defaults.filter(id => !skills.some(skill => skill.id === id));

  return <>
    <div className="settings-title section-title"><div><h3>{t("Skills")}</h3><p>{t("Copy a standard SKILL.md folder into this workspace, then refresh the list.")}</p></div><div className="skill-settings-header-actions"><button className="settings-header-action" onClick={() => void refresh()} disabled={busy}><RefreshCw/>{t("Refresh")}</button><button className="settings-header-action" onClick={() => void openFolder()}><FolderOpen/>{t("Open in Finder")}</button></div></div>
    <div className="skill-settings-layout">
      <div className="skill-settings-list">
        {skills.map(skill => <div className="skill-settings-row" key={skill.id}>
          <button className={selected === skill.id ? "selected" : ""} onClick={() => setSelected(skill.id)}><strong>{skill.name}</strong><small>{skill.error || skill.description}</small></button>
          <label title={t("Use by default in new conversations")}><input type="checkbox" checked={defaults.includes(skill.id)} disabled={!!skill.error} onChange={() => void toggleDefault(skill.id)}/>{t("Default")}</label>
        </div>)}
        {missingDefaults.map(id => <div className="skill-settings-row" key={id}><span className="skill-missing-default">{id}{" "}{t("· missing")}</span><label><input type="checkbox" checked onChange={() => void toggleDefault(id)}/>{t("Default")}</label></div>)}
        {!skills.length && !missingDefaults.length && <p>{t("No skills yet. Open the folder in Finder to add one.")}</p>}
      </div>
      <div className="skill-settings-preview">
        {chosen ? <><h4>{chosen.name}</h4><p>{chosen.error || chosen.description}</p><p>{t("Folder ID:")}{" "}{chosen.id}</p><p>{t("Enable Tools to read referenced files or let the model discover and load skills. Scripts are not executed automatically.")}</p>{!chosen.error && <pre>{chosen.content}</pre>}</> : <p>{t("Select a skill to read its SKILL.md. Add, edit, or remove skill folders in Finder. Referenced files require Tools; scripts are not executed automatically.")}</p>}
      </div>
    </div>
    {error && <p role="alert" className="skill-error">{error}</p>}
  </>;
}
