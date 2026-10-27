import { useI18n } from "./i18n";
import { useCallback, useEffect, useRef, useState } from "react";
import { FolderOpen, RefreshCw, Pencil, Trash2 } from "lucide-react";
import { api, type MemoryEntry } from "./api";
import { errorMessage, type ConversationMeta } from "./model";
import { MarkdownContent } from "./MarkdownContent";
import "./memory-settings.css";

export function MemorySettings({workspaceRoot,conversations=[],onOpenSource}:{workspaceRoot:string;conversations?:ConversationMeta[];onOpenSource?:(id:string,messageId:string|null)=>void}) {
  const {t,locale}=useI18n();
  const [entries,setEntries]=useState<MemoryEntry[]>([]);
  const [selected,setSelected]=useState("");
  const [query,setQuery]=useState("");
  const [scope,setScope]=useState("all");
  const [draft,setDraft]=useState<MemoryEntry|null>(null);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const request=useRef(0);
  const pending=useRef(false);
  const dirty=useRef(false);dirty.current=!!draft;
  const refresh=useCallback(async()=>{
    if(pending.current)return;
    const sequence=++request.current;
    setBusy(true);
    try{const next=await api.memory(workspaceRoot);if(sequence!==request.current)return;setEntries(next);setSelected(current=>next.some(entry=>entry.id===current)?current:next[0]?.id||"");setError("")}
    catch(cause){if(sequence===request.current)setError(errorMessage(cause))}
    finally{if(sequence===request.current)setBusy(false)}
  },[workspaceRoot]);
  useEffect(()=>{
    void refresh();
    const focus=()=>{if(!dirty.current&&!pending.current)void refresh()};
    window.addEventListener("focus",focus);
    return()=>{request.current++;window.removeEventListener("focus",focus)};
  },[refresh]);
  const chosen=entries.find(entry=>entry.id===selected);
  const filtered=entries.filter(entry=>(scope==="all"||entry.scope===scope)&&`${entry.title} ${entry.tags.join(" ")} ${entry.content}`.toLowerCase().includes(query.toLowerCase().trim()));
  const source=chosen?.source&&conversations.find(chat=>chat.id===chosen.source!.conversation_id);
  const owner=chosen?.conversation_id&&conversations.find(chat=>chat.id===chosen.conversation_id);
  const mutate=async(execute:()=>Promise<void>)=>{
    if(pending.current)return;
    pending.current=true;
    const sequence=++request.current;
    setBusy(true);setError("");
    try{await execute()}catch(cause){if(sequence===request.current)setError(errorMessage(cause))}
    finally{pending.current=false;if(sequence===request.current)setBusy(false)}
  };
  const save=()=>{
    if(!draft)return;
    const value={...draft,tags:draft.tags.map(tag=>tag.trim()).filter(Boolean)};
    void mutate(async()=>{const saved=await api.updateMemory(workspaceRoot,value);setEntries(current=>current.map(entry=>entry.id===saved.id?saved:entry));setDraft(null)});
  };
  const remove=()=>{
    if(!chosen||!window.confirm(t("Permanently delete memory “{value0}”? The source conversation will be kept.",{value0:chosen.title})))return;
    const value=chosen;
    void mutate(async()=>{await api.deleteMemory(workspaceRoot,value.id,value.revision);setEntries(current=>current.filter(entry=>entry.id!==value.id));setSelected("");setDraft(null)});
  };
  return <>
    <div className="settings-title section-title"><div><h3>{t("Memory")}</h3><p>{t("Explicitly saved facts, decisions and preferences for this workspace.")}</p></div><div className="memory-header-actions">
      <button className="settings-header-action" disabled={busy||!!draft} onClick={()=>void refresh()}><RefreshCw/>{t("Refresh")}</button>
      <button className="settings-header-action" disabled={busy} onClick={()=>void api.openMemoryFolder(workspaceRoot).catch(cause=>setError(errorMessage(cause)))}><FolderOpen/>{t("Open in Finder")}</button>
    </div></div>
    <p className="memory-notice">{t("Memory is stored unencrypted. Changes here apply immediately, independently of Save settings. Tools must be enabled to recall memory; nothing is automatically added to prompts.")}</p>
    <div className="memory-filters"><input aria-label={t("Search memory")} placeholder={t("Search title, tags or text")} value={query} disabled={!!draft} onChange={event=>setQuery(event.target.value)}/><select aria-label={t("Memory scope")} value={scope} disabled={!!draft} onChange={event=>setScope(event.target.value)}><option value="all">{t("All scopes")}</option><option value="workspace">{t("Workspace")}</option><option value="conversation">{t("Conversation")}</option></select></div>
    {error && <p className="memory-error" role="alert">{error} {draft && t("Your edits are preserved. Cancel and refresh to inspect the latest entry before retrying.")}</p>}
    <div className="memory-layout"><div className="memory-list" aria-label={t("Saved memories")}>
      {filtered.map(entry=><button key={entry.id} className={selected===entry.id?"selected":""} disabled={busy||!!draft} onClick={()=>setSelected(entry.id)}><strong>{entry.title}</strong><small>{entry.scope==="workspace" ? t("Workspace") : t("Conversation")}{entry.tags.length ? ` · ${entry.tags.join(", ")}` : ""}</small></button>)}
      {!filtered.length && <p>{busy ? t("Loading memory…") : entries.length ? t("No matching memories.") : t("No memories yet. Ask the model to remember a fact or decision with Tools enabled.")}</p>}
    </div><div className="memory-preview">
      {chosen ? <>
        {draft?<><label>{t("Title")}<input aria-label={t("Memory title")} value={draft.title} maxLength={160} disabled={busy} onChange={event=>setDraft({...draft,title:event.target.value})}/></label><label>{t("Tags")}<input aria-label={t("Memory tags")} value={draft.tags.join(", ")} disabled={busy} onChange={event=>setDraft({...draft,tags:event.target.value.split(",")})}/></label><label>{t("Content")}<textarea aria-label={t("Memory content")} rows={10} maxLength={4000} value={draft.content} disabled={busy} onChange={event=>setDraft({...draft,content:event.target.value})}/></label><div className="memory-actions"><button className="settings-action-button" disabled={busy} onClick={()=>setDraft(null)}>{t("Cancel edit")}</button><button className="primary" disabled={busy||!draft.title.trim()||!draft.content.trim()} onClick={save}>{t("Save memory")}</button></div></>:<>
          <h4>{chosen.title}</h4><MarkdownContent onOpenLinkError={cause=>setError(errorMessage(cause))}>{chosen.content}</MarkdownContent>
          <div className="memory-actions"><button className="settings-action-button" disabled={busy} onClick={()=>setDraft({...chosen,tags:[...chosen.tags]})}><Pencil/>{t("Edit")}</button><button className="settings-action-button" disabled={busy} onClick={remove}><Trash2/>{t("Delete memory")}</button></div>
        </>}
        <dl className="memory-metadata"><div><dt>{t("Scope")}</dt><dd>{t(chosen.scope)}{chosen.conversation_id&&` · ${owner?owner.title:t("Owner conversation unavailable")}`}</dd></div><div><dt>{t("Tags")}</dt><dd>{chosen.tags.join(", ") || t("None")}</dd></div><div><dt>{t("Created")}</dt><dd>{new Date(chosen.created_at).toLocaleString(locale)}</dd></div><div><dt>{t("Updated")}</dt><dd>{new Date(chosen.updated_at).toLocaleString(locale)}</dd></div><div><dt>{t("Source")}</dt><dd>{!chosen.source ? t("No recorded source") : source ? <button className="settings-action-button" disabled={busy||!!draft||!onOpenSource} onClick={()=>onOpenSource?.(source.id,chosen.source!.message_id)}>{source.title}{source.encrypted ? t(" · encrypted") : ""}</button> : t("Source conversation unavailable")}</dd></div><div><dt>{t("ID")}</dt><dd>{chosen.id}</dd></div></dl>
      </> : <p>{t("Select a memory to view its content and source.")}</p>}
    </div></div>
  </>;
}
