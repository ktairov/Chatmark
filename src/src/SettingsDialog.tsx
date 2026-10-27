import { I18nProvider, useI18n } from "./i18n";
import { useState } from "react";
import { Bot, Brain, FolderOpen, Palette, Sparkles, Type, Upload, BookOpen, Wrench, Keyboard, Languages } from "lucide-react";
import { KeybindingSettings } from "./KeybindingSettings";
import { api } from "./api";
import { appearanceDefaults, fontOptions, type ColorMode, type FontId } from "./appearance";
import { type AppSettings, type SettingsInput, type ConversationMeta } from "./model";
import { MemorySettings } from "./MemorySettings";
import { themeOptions } from "./themes";
import { ProviderSettings } from "./ProviderSettings";
import { Modal } from "./AppDialogs";
import { SkillSettings } from "./SkillSettings";
import { ToolsSettings } from "./ToolsSettings";
import "./settings-dialog.css";

import defaultCompactPrompt from "../src-tauri/prompts/compact.md?raw";

export function SettingsDialog({value,availableModels,preview,save,close,manageWorkspaces,onSkillsChanged,conversations,onOpenMemorySource}:{value:AppSettings;availableModels:Record<string,string[]>;preview:(value:SettingsInput)=>void;save:(value:SettingsInput)=>void;close:()=>void;manageWorkspaces:()=>void;onSkillsChanged:()=>void;conversations?:ConversationMeta[];onOpenMemorySource?:(id:string,messageId:string|null)=>void}){
  const [section,setSection]=useState<"general"|"language"|"appearance"|"themes"|"providers"|"compact"|"skills"|"tools"|"memory"|"keybindings">("general");
  const [draft,setDraft]=useState<SettingsInput>({...value,brave_search_key:"",remove_brave_search_key:false,providers:value.providers.map(provider=>({...provider,api_key:"",remove_api_key:false}))});
  const {t}=useI18n(draft.language||"system");
  const change=<Key extends keyof SettingsInput>(key:Key,value:SettingsInput[Key])=>{const next={...draft,[key]:value};setDraft(next);preview(next)};
  const resetAppearance=()=>{const next={...draft,...appearanceDefaults};setDraft(next);preview(next)};
  return <I18nProvider language={draft.language||"system"}><Modal title={t("Settings")} close={close} wide><div className="settings-layout"><nav className="settings-nav" aria-label={t("Settings sections")}>
    <button className={section==="general"?"selected":""} onClick={()=>setSection("general")}><FolderOpen/>{t("General")}</button>
    <button className={section==="language"?"selected":""} onClick={()=>setSection("language")}><Languages/>{t("Language")}</button>
    <button className={section==="appearance"?"selected":""} onClick={()=>setSection("appearance")}><Type/>{t("Appearance")}</button>
    <button className={section==="keybindings"?"selected":""} onClick={()=>setSection("keybindings")}><Keyboard/>{t("Keybindings")}</button>
    <button className={section==="themes"?"selected":""} onClick={()=>setSection("themes")}><Palette/>{t("Themes")}</button>
    <button className={section==="providers"?"selected":""} onClick={()=>setSection("providers")}><Bot/>{t("Providers")}</button>
    <button className={section==="skills"?"selected":""} onClick={()=>setSection("skills")}><BookOpen/>{t("Skills")}</button>
    <button className={section==="tools"?"selected":""} onClick={()=>setSection("tools")}><Wrench/>{t("Tools")}</button>
    <button className={section==="memory"?"selected":""} onClick={()=>setSection("memory")}><Brain/>{t("Memory")}</button>
    <button className={section==="compact"?"selected":""} onClick={()=>setSection("compact")}><Sparkles/>{t("Compact")}</button>
  </nav><div className="settings-body">
    {section==="language"&&<><div className="settings-title"><h3>{t("Language")}</h3><p>{t("Choose the language used for menus, settings and controls.")}</p></div><label className="setting-row"><span><strong>{t("Interface language")}</strong><small>{t("Conversation text and model instructions are not translated.")}</small></span><div className="setting-controls"><select aria-label={t("Interface language")} value={draft.language||"system"} onChange={event=>change("language",event.target.value as "system"|"en"|"ru")}><option value="system">{t("System")}</option><option value="en" lang="en">{t("English")}</option><option value="ru" lang="ru">{t("Russian")}</option></select></div></label><p>{t("Changes are previewed immediately. Save settings to keep your choice.")}</p></>}
    {section==="general" && <><div className="settings-title"><h3>{t("General")}</h3><p>{t("Workspace and portable settings backup.")}</p></div><section><h3>{t("Workspace")}</h3><p title={value.workspace_root}>{value.workspace_root}</p><button className="settings-action-button" onClick={manageWorkspaces}><FolderOpen/>{t("Manage workspaces…")}</button><p>{t("Chats remain portable Markdown files and can be synchronized with your own Git repository.")}</p></section><section><h3>{t("Settings backup")}</h3><button className="settings-action-button" onClick={async()=>{const directory=await api.chooseExportFolder();if(directory)window.alert(t("Exported without API keys to {value0}",{value0:await api.exportSettings(directory)}))}}><Upload/>{t("Export without secrets")}</button></section></>}
    {section==="appearance" && <>
      <div className="settings-title"><h3>{t("Appearance")}</h3><p>{t("Fonts and dimensions adapted from Plainmark.")}</p></div>
      <div className="setting-group"><span>{t("Color mode")}</span><div className="settings-segmented">{([['system','System'],['light','Day'],['dark','Night']] as Array<[ColorMode,string]>).map(([id,label])=><button key={id} className={draft.color_mode===id?"selected":""} onClick={()=>change("color_mode",id)}>{t(label)}</button>)}</div></div>
      <div className="setting-row"><span><strong>{t("Interface font")}</strong><small>{t("Sidebar and controls")}</small></span><div className="setting-controls"><select value={draft.ui_font} onChange={e=>change("ui_font",e.target.value as FontId)}>{fontOptions.map(option=><option key={option.id} value={option.id}>{t(option.label)}</option>)}</select><select value={draft.sidebar_font_size} onChange={e=>change("sidebar_font_size",Number(e.target.value))}>{Array.from({length:11},(_,i)=>i+11).map(size=><option key={size} value={size}>{size}{" "}{t("px")}</option>)}</select></div></div>
      <div className="setting-row"><span><strong>{t("Reading font")}</strong><small>{t("Messages and Markdown")}</small></span><div className="setting-controls"><select value={draft.reading_font} onChange={e=>change("reading_font",e.target.value as FontId)}>{fontOptions.map(option=><option key={option.id} value={option.id}>{t(option.label)}</option>)}</select><select value={draft.content_font_size} onChange={e=>change("content_font_size",Number(e.target.value))}>{Array.from({length:14},(_,i)=>i+13).map(size=><option key={size} value={size}>{size}{" "}{t("px")}</option>)}</select></div></div>
      <label className="setting-slider"><span><strong>{t("Conversation width")}</strong><output>{draft.content_width}{t("px")}</output></span><input type="range" min="560" max="1400" step="20" value={draft.content_width} onChange={e=>change("content_width",Number(e.target.value))}/></label>
      <div className="appearance-reset"><button onClick={resetAppearance}>{t("Reset appearance")}</button></div>
    </>}
    {section==="themes" && <><div className="settings-title"><h3>{t("Themes")}</h3><p>{t("Original Plainmark palettes for Day and Night modes.")}</p></div>{([['day_theme','Day theme','light'],['night_theme','Night theme','dark']] as const).map(([key,label,mode])=><section className="theme-section" key={key}><div className="theme-section-heading"><h4>{t(label)}</h4></div><div className="theme-grid">{themeOptions.map(option=><button key={option.id} className={`theme-card ${draft[key]===option.id?"selected":""}`} onClick={()=>{const next={...draft,[key]:option.id};setDraft(next);preview({...next,color_mode:mode})}}><span className="theme-swatches">{option[mode==="light"?"day":"night"].map(color=><i key={color} style={{background:color}}/>)}</span><strong>{t(option.label)}</strong>{draft[key]===option.id&&<span>✓</span>}</button>)}</div></section>)}</>}
    {section==="providers" && <ProviderSettings draft={draft} saved={value.providers} availableModels={availableModels} onChange={setDraft}/>}
    {section==="keybindings" && <KeybindingSettings value={draft.keybindings} onChange={keybindings=>setDraft({...draft,keybindings})}/>}
    {section==="skills" && <SkillSettings onChanged={onSkillsChanged}/>}
    {section==="tools" && <ToolsSettings draft={draft} saved={value} onChange={setDraft}/>}
    {section==="memory" && <MemorySettings key={value.workspace_root} workspaceRoot={value.workspace_root} conversations={conversations} onOpenSource={onOpenMemorySource}/>}
    {section==="compact" && <><div className="settings-title section-title"><div><h3>{t("Compact")}</h3><p>{t("Global prompt used for future context compaction.")}</p></div><button className="settings-header-action" onClick={()=>setDraft({...draft,compact_prompt:defaultCompactPrompt})}>{t("Restore default")}</button></div><textarea rows={10} value={draft.compact_prompt} onChange={e=>setDraft({...draft,compact_prompt:e.target.value})}/></>}
  </div></div><footer className="modal-footer"><button onClick={close}>{t("Cancel")}</button><button className="primary" onClick={()=>save(draft)}>{t("Save settings")}</button></footer></Modal></I18nProvider>;
}
