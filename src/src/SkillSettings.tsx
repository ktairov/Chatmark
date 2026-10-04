import { useEffect, useState } from "react";
import { api, type Skill } from "./api";
import { errorMessage } from "./model";
import "./skills.css";

const template = (id: string) => `---\nname: ${id}\ndescription: Describe when to use this skill.\n---\n\nWrite instructions for the model here.\n`;

export function SkillSettings({ onChanged }: { onChanged: () => void }) {
  const [skills, setSkills] = useState<Skill[]>([]);
  const [defaults, setDefaults] = useState<string[]>([]);
  const [selected, setSelected] = useState("");
  const [id, setId] = useState("");
  const [content, setContent] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const refresh = async () => {
    const [next, selectedDefaults] = await Promise.all([api.skills(), api.defaultSkills()]);
    setSkills(next);
    setDefaults(selectedDefaults);
    onChanged();
  };
  useEffect(() => { void refresh().catch(error => setError(errorMessage(error))); }, []);
  const choose = (skill: Skill) => { setSelected(skill.id); setId(skill.id); setContent(skill.content); setError(""); };
  const create = () => { setSelected(""); setId(""); setContent(""); setError(""); };
  const save = async () => {
    setBusy(true); setError("");
    try {
      const normalized = id.trim();
      await api.saveSkill(normalized, content || template(normalized));
      await refresh();
      setSelected(normalized);
    } catch (cause) { setError(errorMessage(cause)); }
    finally { setBusy(false); }
  };
  const remove = async () => {
    if (!selected || !window.confirm(`Delete skill “${selected}” from this workspace?`)) return;
    setBusy(true); setError("");
    try {
      await api.deleteSkill(selected);
      if (defaults.includes(selected)) await api.setDefaultSkills(defaults.filter(value => value !== selected));
      create(); await refresh();
    } catch (cause) { setError(errorMessage(cause)); }
    finally { setBusy(false); }
  };
  const toggleDefault = async (skillId: string) => {
    setError("");
    try { setDefaults(await api.setDefaultSkills(defaults.includes(skillId) ? defaults.filter(value => value !== skillId) : [...defaults, skillId])); onChanged(); }
    catch (cause) { setError(errorMessage(cause)); }
  };

  return <>
    <div className="settings-title section-title"><div><h3>Skills</h3><p>Workspace-local instructions. Skills do not run code or grant tool access.</p></div><button onClick={create}>New skill</button></div>
    <div className="skill-settings-layout">
      <div className="skill-settings-list">
        {skills.map(skill => <div className="skill-settings-row" key={skill.id}>
          <button className={selected === skill.id ? "selected" : ""} onClick={() => choose(skill)}><strong>{skill.id}</strong><small>{skill.description}</small></button>
          <label title="Use by default in new conversations"><input type="checkbox" checked={defaults.includes(skill.id)} onChange={() => void toggleDefault(skill.id)}/>Default</label>
        </div>)}
        {!skills.length && <p>No skills yet.</p>}
      </div>
      <div className="skill-settings-editor">
        <label>Skill ID<input value={id} onChange={event => setId(event.target.value)} disabled={!!selected} placeholder="explain-code"/></label>
        <label>SKILL.md<textarea spellCheck={false} value={content} onChange={event => setContent(event.target.value)} placeholder={template(id || "skill-name")}/></label>
        <p>Review instructions before using a skill. Files are stored in .chatmark/skills.</p>
        {error && <p role="alert" className="skill-error">{error}</p>}
        <div className="skill-settings-actions"><button disabled={!selected || busy} onClick={() => void remove()}>Delete</button><button className="primary" disabled={!id.trim() || busy} onClick={() => void save()}>{busy ? "Saving…" : "Save skill"}</button></div>
      </div>
    </div>
  </>;
}
