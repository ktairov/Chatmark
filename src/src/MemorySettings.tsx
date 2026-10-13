import { useCallback, useEffect, useRef, useState } from "react";
import { FolderOpen, RefreshCw, Pencil, Trash2 } from "lucide-react";
import { api, type MemoryEntry } from "./api";
import { errorMessage, type ConversationMeta } from "./model";
import { MarkdownContent } from "./MarkdownContent";
import "./memory-settings.css";

export function MemorySettings({workspaceRoot,conversations=[],onOpenSource}:{workspaceRoot:string;conversations?:ConversationMeta[];onOpenSource?:(id:string,messageId:string|null)=>void}) {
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
    if(!chosen||!window.confirm(`Permanently delete memory “${chosen.title}”? The source conversation will be kept.`))return;
    const value=chosen;
    void mutate(async()=>{await api.deleteMemory(workspaceRoot,value.id,value.revision);setEntries(current=>current.filter(entry=>entry.id!==value.id));setSelected("");setDraft(null)});
  };
  return <>
    <div className="settings-title section-title"><div><h3>Memory</h3><p>Explicitly saved facts, decisions and preferences for this workspace.</p></div><div className="memory-header-actions">
      <button className="settings-header-action" disabled={busy||!!draft} onClick={()=>void refresh()}><RefreshCw/>Refresh</button>
      <button className="settings-header-action" disabled={busy} onClick={()=>void api.openMemoryFolder(workspaceRoot).catch(cause=>setError(errorMessage(cause)))}><FolderOpen/>Open in Finder</button>
    </div></div>
    <p className="memory-notice">Memory is stored unencrypted. Changes here apply immediately, independently of Save settings. Tools must be enabled to recall memory; nothing is automatically added to prompts.</p>
    <div className="memory-filters"><input aria-label="Search memory" placeholder="Search title, tags or text" value={query} disabled={!!draft} onChange={event=>setQuery(event.target.value)}/><select aria-label="Memory scope" value={scope} disabled={!!draft} onChange={event=>setScope(event.target.value)}><option value="all">All scopes</option><option value="workspace">Workspace</option><option value="conversation">Conversation</option></select></div>
    {error&&<p className="memory-error" role="alert">{error} {draft&&"Your edits are preserved. Cancel and refresh to inspect the latest entry before retrying."}</p>}
    <div className="memory-layout"><div className="memory-list" aria-label="Saved memories">
      {filtered.map(entry=><button key={entry.id} className={selected===entry.id?"selected":""} disabled={busy||!!draft} onClick={()=>setSelected(entry.id)}><strong>{entry.title}</strong><small>{entry.scope==="workspace"?"Workspace":"Conversation"}{entry.tags.length?` · ${entry.tags.join(", ")}`:""}</small></button>)}
      {!filtered.length&&<p>{busy?"Loading memory…":entries.length?"No matching memories.":"No memories yet. Ask the model to remember a fact or decision with Tools enabled."}</p>}
    </div><div className="memory-preview">
      {chosen?<>
        {draft?<><label>Title<input aria-label="Memory title" value={draft.title} maxLength={160} disabled={busy} onChange={event=>setDraft({...draft,title:event.target.value})}/></label><label>Tags<input aria-label="Memory tags" value={draft.tags.join(", ")} disabled={busy} onChange={event=>setDraft({...draft,tags:event.target.value.split(",")})}/></label><label>Content<textarea aria-label="Memory content" rows={10} maxLength={4000} value={draft.content} disabled={busy} onChange={event=>setDraft({...draft,content:event.target.value})}/></label><div className="memory-actions"><button className="settings-action-button" disabled={busy} onClick={()=>setDraft(null)}>Cancel edit</button><button className="primary" disabled={busy||!draft.title.trim()||!draft.content.trim()} onClick={save}>Save memory</button></div></>:<>
          <h4>{chosen.title}</h4><MarkdownContent onOpenLinkError={cause=>setError(errorMessage(cause))}>{chosen.content}</MarkdownContent>
          <div className="memory-actions"><button className="settings-action-button" disabled={busy} onClick={()=>setDraft({...chosen,tags:[...chosen.tags]})}><Pencil/>Edit</button><button className="settings-action-button" disabled={busy} onClick={remove}><Trash2/>Delete memory</button></div>
        </>}
        <dl className="memory-metadata"><div><dt>Scope</dt><dd>{chosen.scope}{chosen.conversation_id&&` · ${owner?owner.title:"Owner conversation unavailable"}`}</dd></div><div><dt>Tags</dt><dd>{chosen.tags.join(", ")||"None"}</dd></div><div><dt>Created</dt><dd>{new Date(chosen.created_at).toLocaleString()}</dd></div><div><dt>Updated</dt><dd>{new Date(chosen.updated_at).toLocaleString()}</dd></div><div><dt>Source</dt><dd>{!chosen.source?"No recorded source":source?<button className="settings-action-button" disabled={busy||!!draft||!onOpenSource} onClick={()=>onOpenSource?.(source.id,chosen.source!.message_id)}>{source.title}{source.encrypted?" · encrypted":""}</button>:"Source conversation unavailable"}</dd></div><div><dt>ID</dt><dd>{chosen.id}</dd></div></dl>
      </>:<p>Select a memory to view its content and source.</p>}
    </div></div>
  </>;
}
