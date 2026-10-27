import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { Bot, CheckSquare, ChevronRight, Copy, FileText, GitBranch, Pencil, RotateCcw, Send, Sparkles, Trash2, User } from "lucide-react";
import { api, type ToolActivity } from "./api";
import { MarkdownContent } from "./MarkdownContent";
import { ToolActivityList } from "./ToolActivityList";
import { ArticleCards } from "./ArticleCards";
import { GenerationActivity } from "./GenerationActivity";
import { displayDate, type Attachment, type Message } from "./model";

function ImageAttachment({conversationId,attachment}:{conversationId:string;attachment:Attachment}){
  const [source,setSource]=useState("");
  useEffect(()=>{let active=true;void api.readImageAttachment(conversationId,attachment.id).then(value=>{if(active)setSource(value)}).catch(()=>{});return()=>{active=false}},[conversationId,attachment.id]);
  return source?<img className="message-image" src={source} alt={attachment.name}/>:<span className="chip">{attachment.name}</span>;
}
export function MessageCard({message,headerExtra,conversationId,selected,editing,editingBusy,streaming,readOnly,toolActivity=[],toolActivityActive=false,generationStatus,onEditingChange,onEditingSave,onEditingCancel,onSelect,onEdit,onDelete,onFork,onRestore,onContinue,onRegenerate,onOpenLinkError,onOpenReference}:{message:Message;headerExtra?:ReactNode;conversationId?:string;selected?:boolean;editing?:string;editingBusy?:boolean;streaming?:boolean;readOnly?:boolean;toolActivity?:ToolActivity[];toolActivityActive?:boolean;generationStatus?:string;onEditingChange?:(content:string)=>void;onEditingSave?:()=>void;onEditingCancel?:()=>void;onSelect?:()=>void;onEdit:()=>void;onDelete:()=>void;onFork:()=>void;onRestore?:()=>void;onContinue?:()=>void;onRegenerate?:()=>void;onOpenLinkError?:(error:unknown)=>void;onOpenReference?:(conversationId:string,messageId:string|null)=>void}){
  const editorRef=useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(()=>{const editor=editorRef.current;if(!editor||editing===undefined)return;editor.style.height="auto";editor.style.height=`${editor.scrollHeight}px`},[editing]);
  const roleIcon=message.role==="user"?<User/>:message.role==="assistant"?<Bot/>:message.role==="summary"?<Sparkles/>:<FileText/>;
  return <article data-message-id={message.id} className={`message message-${message.role} ${selected?"compact-selected":""} ${editing!==undefined?"message-editing":""}`}>
    <div className="message-rail"><span className="avatar">{roleIcon}</span><span className="rail-line"/></div>
    <div className="message-main"><header><strong>{message.role[0].toUpperCase()+message.role.slice(1)}</strong><span>{displayDate(message.created_at)}</span>{message.model&&<span className="chip">{message.model}</span>}{message.role==="summary"&&message.input_tokens!=null&&<span className="chip" title={`${message.summary_edits?.length||0} manual summary edits`}>~{message.input_tokens} → ~{message.output_tokens} tokens</span>}{headerExtra}{message.inconsistent&&<span className="chip warning">Earlier history changed</span>}</header>
      {!!message.reasoning&&<details className="reasoning-block" open={streaming||undefined}><summary><ChevronRight/><span>{streaming&&!message.content?"Thinking…":"Thinking"}</span></summary><div className="markdown"><MarkdownContent onOpenLinkError={onOpenLinkError}>{message.reasoning}</MarkdownContent></div></details>}
      {editing!==undefined?<div className="inline-message-editor"><textarea ref={editorRef} autoFocus value={editing} onChange={event=>onEditingChange?.(event.target.value)} onKeyDown={event=>{if(event.key==="Escape")onEditingCancel?.();if(event.key==="Enter"&&(event.metaKey||event.ctrlKey)){event.preventDefault();onEditingSave?.()}}}/><div><span>Markdown · ⌘ Enter to save</span><button onClick={onEditingCancel}>Cancel</button><button className="primary" disabled={editingBusy} onClick={onEditingSave}>{editingBusy?"Saving…":"Save"}</button></div></div>:<div className="markdown"><MarkdownContent onOpenLinkError={onOpenLinkError}>{message.content}</MarkdownContent></div>}
      <ArticleCards conversationId={conversationId} messageId={toolActivityActive&&toolActivity[0]?.message_id||message.id}/>
      <ToolActivityList items={toolActivity} active={toolActivityActive}/>
      {message.error&&<p className="warning">Generation failed: {message.error}</p>}
      {!!message.attachments.length&&<div className="attachments">{message.attachments.map(item=>item.copied&&/\.(png|jpe?g|webp|gif)$/i.test(item.name)&&conversationId?<ImageAttachment key={item.id} conversationId={conversationId} attachment={item}/>:onOpenReference&&(item.kind==="conversation"||item.kind==="message")?<button type="button" className="chip reference-link" key={item.id} onClick={()=>{const [id,messageId]=item.path.split("/",2);onOpenReference(id,messageId||null)}} title="Open referenced conversation">{item.name}</button>:<span className="chip" key={item.id}>{item.name}</span>)}</div>}
      {editing===undefined&&<footer className="message-footer"><GenerationActivity active={!!streaming||toolActivityActive} tools={toolActivity} thinking={!!message.reasoning&&!message.content} status={generationStatus}/><div className="message-actions">{!streaming&&<><button onClick={()=>navigator.clipboard.writeText(message.content)}><Copy/>Copy</button>{!readOnly&&<>{onSelect&&<button onClick={onSelect}><CheckSquare/>{selected?"Selected":"Compact"}</button>}{onRestore&&<button onClick={onRestore}><RotateCcw/>Restore range</button>}{onContinue&&<button onClick={onContinue}><Send/>Continue</button>}{onRegenerate&&<button onClick={onRegenerate}><RotateCcw/>Regenerate</button>}<button onClick={onEdit}><Pencil/>Edit</button><button onClick={onFork}><GitBranch/>Branch</button><button onClick={onDelete}><Trash2/>Delete</button></>}</>}</div>{(message.role==="assistant"||message.role==="summary")&&message.tokens_per_second!=null&&<span className="generation-speed" title={message.output_tokens!=null?`${message.output_tokens.toLocaleString()} generated tokens`:"Generation speed"}>{message.tokens_per_second.toFixed(1)} tok/s</span>}</footer>}
    </div>
  </article>;
}
