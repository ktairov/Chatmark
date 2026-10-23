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
  const choices=settings?.providers.filter(provider=>provider.kind!=="chatgpt").flatMap(provider=>modelEntries(provider).map(model=>({value:JSON.stringify([provider.id,model.id]),label:`${provider.name} · ${model.displayName}`})))||[];
  const ready=!!options&&options.modes.includes(mode)&&choices.some(choice=>choice.value===key)&&!task.skill_ids.some(id=>!skills.some(skill=>skill.id===id&&!skill.error));
  useEffect(()=>onReady(ready),[ready,onReady]);
  const tools=task.files_enabled||task.web_enabled;
  return <fieldset className="task-execution"><legend>Execution</legend>
    {settings?.providers.some(provider=>provider.id===task.provider_id&&provider.kind==="chatgpt")&&<p role="alert">ChatGPT Plan scheduled execution is not enabled yet. Choose another provider for this task.</p>}
    <label>Model<select aria-label="Task model" value={key} disabled={busy} onChange={event=>{const [provider_id,model]=JSON.parse(event.target.value) as string[];onChange({...task,provider_id,model,thinking_mode:"auto"});}}>
      {!choices.some(choice=>choice.value===key)&&<option value={key} disabled>{task.model} (not configured)</option>}
      {choices.map(choice=><option key={choice.value} value={choice.value}>{choice.label}</option>)}
    </select></label>
    <label>Thinking<select aria-label="Task thinking mode" value={mode} disabled={busy||!options} onChange={event=>onChange({...task,thinking_mode:event.target.value})}>
      {!options?.modes.includes(mode)&&<option value={mode} disabled>{mode.charAt(0).toUpperCase()+mode.slice(1)}</option>}
      {options?.modes.map(value=><option key={value} value={value}>{value.charAt(0).toUpperCase()+value.slice(1)}</option>)}
    </select></label>
    {!options?<p role="status">Checking model capabilities…</p>:!options.modes.includes(mode)?<p role="alert">Choose a supported Thinking mode before saving.</p>:options.status!=="verified"?<p>Model capabilities {options.status}; Auto uses the provider default.</p>:null}
    <label className="task-checkbox"><input type="checkbox" checked={tools} disabled={busy} onChange={event=>onChange({...task,files_enabled:event.target.checked,web_enabled:event.target.checked})}/>Tools: workspace files, Python and web</label>
    {tools&&!settings?.has_brave_search_key&&<p className="task-warning" role="status">Web search is unavailable without a Brave Search API key. File tools, Python and reading web pages remain available.</p>}
    <div className="task-skill-choices"><strong>Skills</strong>
      {!skills.length&&!task.skill_ids.length&&<p>No workspace skills.</p>}
      {skills.map(skill=><label className="task-checkbox" key={skill.id} title={skill.error||skill.description}><input type="checkbox" disabled={busy||!!skill.error} checked={task.skill_ids.includes(skill.id)} onChange={event=>onChange({...task,skill_ids:event.target.checked?[...task.skill_ids,skill.id]:task.skill_ids.filter(id=>id!==skill.id)})}/>{skill.name}{skill.error&&" (unavailable)"}</label>)}
      {task.skill_ids.filter(id=>!skills.some(skill=>skill.id===id&&!skill.error)).map(id=><p key={id} role="alert">Unavailable skill: {id} <button type="button" disabled={busy} onClick={()=>onChange({...task,skill_ids:task.skill_ids.filter(value=>value!==id)})}>Remove</button></p>)}
    </div>
  </fieldset>;
}
