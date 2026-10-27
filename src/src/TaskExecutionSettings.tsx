import { useI18n } from "./i18n";
import { useEffect, useState } from "react";
import { api, type ScheduledTask, type Skill, type ThinkingOptions } from "./api";
import type { AppSettings } from "./model";
import { modelEntries } from "./modelCatalog";

export function TaskExecutionSettings({task,settings,skills,busy,onChange,onReady}: {
  task: ScheduledTask;
  settings: AppSettings|null;
  skills: Skill[];
  busy: boolean;
  onChange: (task:ScheduledTask)=>void;
  onReady: (ready:boolean)=>void;
}) {
  const {t}=useI18n();
  const key=JSON.stringify([task.provider_id,task.model]);
  const [capabilities,setCapabilities]=useState<{key:string;options:ThinkingOptions}|null>(null);
  useEffect(()=>{
    let cancelled=false;
    setCapabilities(null);
    const apply=(options:ThinkingOptions)=>{if(!cancelled)setCapabilities({key,options});};
    void api.modelThinkingOptions(task.provider_id,task.model).then(apply).catch(()=>apply({modes:["auto"],status:"unavailable"}));
    return()=>{cancelled=true;};
  },[key,task.provider_id,task.model]);
  const options=capabilities?.key===key?capabilities.options:null;
  const mode=task.thinking_mode||"auto";
  const choices=settings?.providers.flatMap(provider=>modelEntries(provider).map(model=>({value:JSON.stringify([provider.id,model.id]),label:`${provider.name} · ${model.displayName}`})))||[];
  const ready=!!options&&options.modes.includes(mode)&&choices.some(choice=>choice.value===key)&&!task.skill_ids.some(id=>!skills.some(skill=>skill.id===id&&!skill.error));
  useEffect(()=>onReady(ready),[ready,onReady]);
  const tools=task.files_enabled||task.web_enabled;
  return <fieldset className="task-execution"><legend>{t("Execution")}</legend>
    <label>{t("Model")}<select aria-label={t("Task model")} value={key} disabled={busy} onChange={event=>{const [provider_id,model]=JSON.parse(event.target.value) as string[];onChange({...task,provider_id,model,thinking_mode:"auto"});}}>
      {!choices.some(choice=>choice.value===key) && <option value={key} disabled>{task.model}{" "}{t("(not configured)")}</option>}
      {choices.map(choice=><option key={choice.value} value={choice.value}>{choice.label}</option>)}
    </select></label>
    <label>{t("Thinking")}<select aria-label={t("Task thinking mode")} value={mode} disabled={busy||!options} onChange={event=>onChange({...task,thinking_mode:event.target.value})}>
      {!options?.modes.includes(mode) && <option value={mode} disabled>{t(mode.charAt(0).toUpperCase()+mode.slice(1))}</option>}
      {options?.modes.map(value=><option key={value} value={value}>{t(value.charAt(0).toUpperCase()+value.slice(1))}</option>)}
    </select></label>
    {!options ? <p role="status">{t("Checking model capabilities…")}</p> : !options.modes.includes(mode) ? <p role="alert">{t("Choose a supported Thinking mode before saving.")}</p> : options.status!=="verified" ? <p>{t("Model capabilities")}{" "}{options.status}{t("; Auto uses the provider default.")}</p> : null}
    <label className="task-checkbox"><input type="checkbox" checked={tools} disabled={busy} onChange={event=>onChange({...task,files_enabled:event.target.checked,web_enabled:event.target.checked})}/>{t("Tools: workspace files, Python and web")}</label>
    {tools&&!settings?.has_brave_search_key && <p className="task-warning" role="status">{t("Web search is unavailable without a Brave Search API key. File tools, Python and reading web pages remain available.")}</p>}
    <div className="task-skill-choices"><strong>{t("Skills")}</strong>
      {!skills.length&&!task.skill_ids.length && <p>{t("No workspace skills.")}</p>}
      {skills.map(skill=><label className="task-checkbox" key={skill.id} title={skill.error || skill.description}><input type="checkbox" disabled={busy||!!skill.error} checked={task.skill_ids.includes(skill.id)} onChange={event=>onChange({...task,skill_ids:event.target.checked?[...task.skill_ids,skill.id]:task.skill_ids.filter(id=>id!==skill.id)})}/>{skill.name}{skill.error && t(" (unavailable)")}</label>)}
      {task.skill_ids.filter(id=>!skills.some(skill=>skill.id===id&&!skill.error)).map(id=><p key={id} role="alert">{t("Unavailable skill:")}{" "}{id} <button type="button" disabled={busy} onClick={()=>onChange({...task,skill_ids:task.skill_ids.filter(value=>value!==id)})}>{t("Remove")}</button></p>)}
    </div>
  </fieldset>;
}
