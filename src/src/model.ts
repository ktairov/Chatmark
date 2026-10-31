export type MessageRole = "system" | "user" | "assistant" | "tool" | "summary" | "note";
export type MessageState = "active" | "deleted" | "compacted" | "excluded";
export type ThinkingMode = "auto" | "off" | "on" | "minimal" | "low" | "medium" | "high" | "xhigh" | "max";
export const thinkingModeLabel = (mode:string):string => mode==="xhigh"?"xHigh":mode.charAt(0).toUpperCase()+mode.slice(1);

export type Attachment = { id:string; name:string; kind:string; path:string; copied:boolean };
export type Message = {
  id:string; role:MessageRole; content:string; reasoning?:string; created_at:string; author?:string|null;
  provider?:string|null; model?:string|null; thinking_mode?:string|null;
  attachments:Attachment[]; state:MessageState; error?:string|null; interrupted:boolean;
  input_tokens?:number|null; output_tokens?:number|null; tokens_per_second?:number|null; cost?:number|null;
  source_message_ids:string[]; compact_prompt?:string|null;
  summary_edits?:{content:string;edited_at:string}[];
  inconsistent?:boolean;
  skill_ids?:string[];
  task_id?:string|null; run_id?:string|null;
};
export type ConversationMeta = {
  article_source?:{conversation_id:string;message_id:string}|null;
  chatmark_version:number; id:string; title:string; created_at:string; updated_at:string;
  archived:boolean; encrypted:boolean; parent_conversation_id?:string|null;
  forked_from_message_id?:string|null; default_provider?:string|null;
  default_model?:string|null; thinking_mode:string; tags:string[]; pinned:boolean;
  folder:string; attachment_count:number;
  tasks?:ScheduledTask[];
  crypto?:{kdf:string;cipher:string;salt:string;wrap_nonce:string;wrapped_content_key:string}|null;
};
export type Conversation = ConversationMeta & {
  task_runs?:(TaskRun & {task_id:string})[];
  system_prompt:string; messages:Message[];
  context:{include_system_prompt:boolean;include_summaries:boolean;excluded_message_ids:string[];skill_ids?:string[]};
};
export type ProviderKind = "ollama"|"openrouter"|"openai"|"chatgpt"|"anthropic"|"gemini"|"openai_compatible";
export type ProviderModelOption = {id:string;name:string};
export type Provider = {
  id:string; name:string; kind:ProviderKind; base_url:string; has_api_key:boolean;
  models:string[]; model_names?:Record<string,string>; default_model?:string|null; headers:Record<string,string>;
  timeout_seconds:number; thinking_modes:string[]; local:boolean;
  context_windows?:Record<string,number>;
};
export type ProviderInput = Omit<Provider,"id"|"has_api_key"> & {
  id?:string|null; api_key?:string|null; remove_api_key:boolean;
};
export type FolderEntry = { path:string; name:string };
export type AppSettings = { language?:"system"|"en"|"ru";keybindings?:Record<string,string>; workspace_root:string; workspace_roots:string[]; default_provider?:string|null; default_model?:string|null; providers:Provider[]; has_brave_search_key:boolean; brave_search_key_hint?:string|null; compact_prompt:string;color_mode:string;day_theme:string;night_theme:string;ui_font:string;reading_font:string;sidebar_font_size:number;content_font_size:number;content_width:number };
export type SettingsInput = Omit<AppSettings,"providers"|"has_brave_search_key"|"brave_search_key_hint"> & {providers:ProviderInput[];brave_search_key?:string|null;remove_brave_search_key?:boolean};

export type ConversationNode = ConversationMeta & { children:ConversationNode[] };

export function createConversationDraft(settings:AppSettings|null,folder:string,tags:string[]=[]):Conversation{
  const timestamp=new Date().toISOString();
  return {chatmark_version:1,id:`draft-${crypto.randomUUID()}`,title:"New conversation",created_at:timestamp,updated_at:timestamp,archived:false,encrypted:false,thinking_mode:"auto",tags,pinned:false,folder,attachment_count:0,default_provider:settings?.default_provider||null,default_model:settings?.default_model||null,system_prompt:"",messages:[],context:{include_system_prompt:true,include_summaries:true,excluded_message_ids:[],skill_ids:[]}};
}

export function draftHasChanges(initial:Conversation,current:Conversation):boolean{
  return initial.title!==current.title||initial.system_prompt!==current.system_prompt||initial.pinned!==current.pinned||initial.folder!==current.folder||initial.default_provider!==current.default_provider||initial.default_model!==current.default_model||initial.thinking_mode!==current.thinking_mode||JSON.stringify(initial.tags)!==JSON.stringify(current.tags)||JSON.stringify(initial.context)!==JSON.stringify(current.context)||current.messages.length>0;
}

export function buildConversationTree(items:ConversationMeta[],sortMode:"updated"|"created"|"title"="updated"):ConversationNode[]{
  const nodes=new Map(items.map(item=>[item.id,{...item,children:[]} as ConversationNode]));
  const roots:ConversationNode[]=[];
  for(const item of items){
    const node=nodes.get(item.id)!;
    const parent=item.parent_conversation_id&&nodes.get(item.parent_conversation_id);
    if(parent)parent.children.push(node);else roots.push(node);
  }
  const sort=(values:ConversationNode[])=>{values.sort((a,b)=>Number(b.pinned)-Number(a.pinned)||(sortMode==="title"?a.title.localeCompare(b.title):sortMode==="created"?b.created_at.localeCompare(a.created_at):b.updated_at.localeCompare(a.updated_at)));values.forEach(node=>sort(node.children))};
  sort(roots);return roots;
}

export function folderMoveDestination(path:string,parent:string):string|null{
  if(!path||path===parent||parent.startsWith(`${path}/`))return null;
  const currentParent=path.includes("/")?path.slice(0,path.lastIndexOf("/")):"";
  if(parent===currentParent)return null;
  const name=path.slice(currentParent.length?currentParent.length+1:0);
  return parent?`${parent}/${name}`:name;
}

export function visibleMessages(conversation:Conversation):Message[]{
  const excluded=new Set(conversation.context.excluded_message_ids);
  return conversation.messages.filter(message=>message.state==="active"&&!excluded.has(message.id));
}

export function withEditedMessage(conversation:Conversation,messageId:string,content:string,editedAt:string):Conversation|null{
  const index=conversation.messages.findIndex(message=>message.id===messageId);
  if(index<0)return null;
  return {...conversation,messages:conversation.messages.map((message,messageIndex)=>{
    if(messageIndex===index)return {...message,content,...(message.role==="summary"?{summary_edits:[...(message.summary_edits||[]),{content:message.content,edited_at:editedAt}]}:{})};
    return messageIndex>index?{...message,inconsistent:true}:message;
  })};
}

export function estimatedTokens(conversation:Conversation):number{
  const system=conversation.context.include_system_prompt?conversation.system_prompt.length:0;
  const messages=visibleMessages(conversation).filter(message=>conversation.context.include_summaries||message.role!=="summary");
  return Math.ceil((system+messages.reduce((sum,message)=>sum+message.content.length,0))/4);
}

export function displayDate(value:string,locale?:string):string{
  const date=new Date(value);return Number.isNaN(date.valueOf())?value:new Intl.DateTimeFormat(locale,{month:"short",day:"numeric",hour:"2-digit",minute:"2-digit"}).format(date);
}

export function errorMessage(error:unknown):string{
  if(error instanceof Error)return error.message;
  if(typeof error==="string")return error;
  return "Unexpected error";
}
import type { ScheduledTask, TaskRun } from "./api";
