import { useState } from "react";
import { Bot, FolderOpen, Palette, Sparkles, Type, Upload, BookOpen, Wrench } from "lucide-react";
import { api } from "./api";
import { appearanceDefaults, fontOptions, type ColorMode, type FontId } from "./appearance";
import { type AppSettings, type SettingsInput } from "./model";
import { themeOptions } from "./themes";
import { ProviderSettings } from "./ProviderSettings";
import { Modal } from "./AppDialogs";
import { SkillSettings } from "./SkillSettings";
import "./settings-dialog.css";

const defaultCompactPrompt="Summarize the selected conversation range faithfully. Preserve decisions, constraints, unresolved questions, important facts, file paths, commands, and next steps. Remove repetition and conversational filler. Do not invent information.";

export function SettingsDialog({value,availableModels,preview,save,close,manageWorkspaces,onSkillsChanged}:{value:AppSettings;availableModels:Record<string,string[]>;preview:(value:SettingsInput)=>void;save:(value:SettingsInput)=>void;close:()=>void;manageWorkspaces:()=>void;onSkillsChanged:()=>void}){
  const [section,setSection]=useState<"general"|"appearance"|"themes"|"providers"|"compact"|"skills"|"tools">("general");
  const [draft,setDraft]=useState<SettingsInput>({...value,brave_search_key:"",remove_brave_search_key:false,providers:value.providers.map(provider=>({...provider,api_key:"",remove_api_key:false}))});
  const change=<Key extends keyof SettingsInput>(key:Key,value:SettingsInput[Key])=>{const next={...draft,[key]:value};setDraft(next);preview(next)};
  const resetAppearance=()=>{const next={...draft,...appearanceDefaults};setDraft(next);preview(next)};
  return <Modal title="Settings" close={close} wide><div className="settings-layout"><nav className="settings-nav" aria-label="Settings sections">
    <button className={section==="general"?"selected":""} onClick={()=>setSection("general")}><FolderOpen/>General</button>
    <button className={section==="appearance"?"selected":""} onClick={()=>setSection("appearance")}><Type/>Appearance</button>
    <button className={section==="themes"?"selected":""} onClick={()=>setSection("themes")}><Palette/>Themes</button>
    <button className={section==="providers"?"selected":""} onClick={()=>setSection("providers")}><Bot/>Providers</button>
    <button className={section==="skills"?"selected":""} onClick={()=>setSection("skills")}><BookOpen/>Skills</button>
    <button className={section==="tools"?"selected":""} onClick={()=>setSection("tools")}><Wrench/>Tools</button>
    <button className={section==="compact"?"selected":""} onClick={()=>setSection("compact")}><Sparkles/>Compact</button>
  </nav><div className="settings-body">
    {section==="general"&&<><div className="settings-title"><h3>General</h3><p>Workspace and portable settings backup.</p></div><section><h3>Workspace</h3><p title={value.workspace_root}>{value.workspace_root}</p><button className="settings-action-button" onClick={manageWorkspaces}><FolderOpen/>Manage workspaces…</button><p>Chats remain portable Markdown files and can be synchronized with your own Git repository.</p></section><section><h3>Settings backup</h3><button className="settings-action-button" onClick={async()=>{const directory=await api.chooseExportFolder();if(directory)window.alert(`Exported without API keys to ${await api.exportSettings(directory)}`)}}><Upload/>Export without secrets</button></section></>}
    {section==="appearance"&&<>
      <div className="settings-title"><h3>Appearance</h3><p>Fonts and dimensions adapted from Plainmark.</p></div>
      <div className="setting-group"><span>Color mode</span><div className="settings-segmented">{([['system','System'],['light','Day'],['dark','Night']] as Array<[ColorMode,string]>).map(([id,label])=><button key={id} className={draft.color_mode===id?"selected":""} onClick={()=>change("color_mode",id)}>{label}</button>)}</div></div>
      <div className="setting-row"><span><strong>Interface font</strong><small>Sidebar and controls</small></span><div className="setting-controls"><select value={draft.ui_font} onChange={e=>change("ui_font",e.target.value as FontId)}>{fontOptions.map(option=><option key={option.id} value={option.id}>{option.label}</option>)}</select><select value={draft.sidebar_font_size} onChange={e=>change("sidebar_font_size",Number(e.target.value))}>{Array.from({length:11},(_,i)=>i+11).map(size=><option key={size} value={size}>{size} px</option>)}</select></div></div>
      <div className="setting-row"><span><strong>Reading font</strong><small>Messages and Markdown</small></span><div className="setting-controls"><select value={draft.reading_font} onChange={e=>change("reading_font",e.target.value as FontId)}>{fontOptions.map(option=><option key={option.id} value={option.id}>{option.label}</option>)}</select><select value={draft.content_font_size} onChange={e=>change("content_font_size",Number(e.target.value))}>{Array.from({length:14},(_,i)=>i+13).map(size=><option key={size} value={size}>{size} px</option>)}</select></div></div>
      <label className="setting-slider"><span><strong>Conversation width</strong><output>{draft.content_width}px</output></span><input type="range" min="560" max="1400" step="20" value={draft.content_width} onChange={e=>change("content_width",Number(e.target.value))}/></label>
      <div className="appearance-reset"><button onClick={resetAppearance}>Reset appearance</button></div>
    </>}
    {section==="themes"&&<><div className="settings-title"><h3>Themes</h3><p>Original Plainmark palettes for Day and Night modes.</p></div>{([['day_theme','Day theme','light'],['night_theme','Night theme','dark']] as const).map(([key,label,mode])=><section className="theme-section" key={key}><div className="theme-section-heading"><h4>{label}</h4></div><div className="theme-grid">{themeOptions.map(option=><button key={option.id} className={`theme-card ${draft[key]===option.id?"selected":""}`} onClick={()=>{const next={...draft,[key]:option.id};setDraft(next);preview({...next,color_mode:mode})}}><span className="theme-swatches">{option[mode==="light"?"day":"night"].map(color=><i key={color} style={{background:color}}/>)}</span><strong>{option.label}</strong>{draft[key]===option.id&&<span>✓</span>}</button>)}</div></section>)}</>}
    {section==="providers"&&<ProviderSettings draft={draft} saved={value.providers} availableModels={availableModels} onChange={setDraft}/>}
    {section==="skills"&&<SkillSettings onChanged={onSkillsChanged}/>}
    {section==="tools"&&<><div className="settings-title"><h3>Tools</h3><p>Built-in workspace and web tools for model responses.</p></div><section><h3>Brave Search</h3><p>Workspace file tools and Read web page need no API key. Web search uses your Brave Search API key.</p><label className="tool-key-label">API key<input type="password" autoComplete="off" value={draft.brave_search_key||""} placeholder={value.has_brave_search_key&&!draft.remove_brave_search_key?"Saved key (leave blank to keep)":"Enter Brave Search API key"} onChange={event=>setDraft({...draft,brave_search_key:event.target.value,remove_brave_search_key:false})}/></label>{value.has_brave_search_key&&<label className="tool-remove-key"><input type="checkbox" checked={draft.remove_brave_search_key} onChange={event=>setDraft({...draft,remove_brave_search_key:event.target.checked,brave_search_key:""})}/>Remove saved key</label>}<p>The key stays in local app settings and is excluded from settings export.</p></section></>}
    {section==="compact"&&<><div className="settings-title section-title"><div><h3>Compact</h3><p>Global prompt used for future context compaction.</p></div><button className="settings-header-action" onClick={()=>setDraft({...draft,compact_prompt:defaultCompactPrompt})}>Restore default</button></div><textarea rows={10} value={draft.compact_prompt} onChange={e=>setDraft({...draft,compact_prompt:e.target.value})}/></>}
  </div></div><footer className="modal-footer"><button onClick={close}>Cancel</button><button className="primary" onClick={()=>save(draft)}>Save settings</button></footer></Modal>;
}
