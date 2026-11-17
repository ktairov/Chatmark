import { invoke } from "@tauri-apps/api/core";
import { translateDialog } from "./i18n";
import { listen, type UnlistenFn } from "@tauri-apps/api/event";
import { open } from "@tauri-apps/plugin-dialog";
import { revealItemInDir } from "@tauri-apps/plugin-opener";
import type { AppSettings, Attachment, Conversation, ConversationMeta, FolderEntry, MessageRole, ProviderInput, ProviderModelOption, SettingsInput } from "./model";
import type { NativeMenuState, MenuAction } from "./appMenu";
export type { MenuAction } from "./appMenu";

export type ModelCatalog = {provider_id:string;models:string[]};
export type ChatgptSession = {registered:boolean;signed_in:boolean;plan_enabled:boolean;expired:boolean;email:string|null;expires_at:number|null;earliest_refresh_at:number|null;can_refresh:boolean;warning:string|null};
export type ScheduledTask = {id:string;name:string;conversation_id:string;prompt:string;provider_id:string;model:string;thinking_mode:string|null;skill_ids:string[];files_enabled:boolean;web_enabled:boolean;context_references?:Attachment[];source_message_ids?:string[]|null;include_last_result?:boolean;result_mode?:"report"|"monitor";enabled:boolean;schedule:{frequency:"daily"|"weekly"|"interval";time:string;days:number[];interval_minutes?:number};created_at:string;updated_at:string;seen_run_id?:string|null};
export type TaskRun = {id:string;started_at:string;finished_at:string|null;status:"queued"|"running"|"completed"|"failed"|"skipped"|"unchanged"|"stopped";error:string|null;progress?:TaskProgress|null};
export type TaskView = ScheduledTask & {next_run:string|null;last_run:TaskRun|null;scheduler_registered:boolean;error?:string|null;unread?:boolean};
export type TaskProgress = {run_id:string;content:string;reasoning:string;tools:ToolActivity[];started_at:string;updated_at:string;generation_status?:string};
export type ModelContext = {allocated_context:number|null;model_limit:number|null};
export type ThinkingOptions = {modes:string[];status:"verified"|"unknown"|"unavailable"};
export type Skill = {id:string;name:string;description:string;content:string;error?:string|null};
export type MemoryEntry = {id:string;title:string;content:string;tags:string[];scope:"workspace"|"conversation";conversation_id:string|null;source:{conversation_id:string;message_id:string|null}|null;created_at:string;updated_at:string;revision:string};
export type ToolActivity = {conversation_id:string;workspace_root:string;message_id:string;call_id:string;name:string;target:string;status:"started"|"completed"|"failed"|"stopped";arguments?:Record<string,string|number|boolean>;summary?:string|null;error?:string|null};

export type NewConversation = { title?:string|null;parent_conversation_id?:string|null;forked_from_message_id?:string|null;default_provider?:string|null;default_model?:string|null;system_prompt?:string|null;tags:string[];folder:string };
export type NewMessage = { role:MessageRole;content:string;author?:string|null;provider?:string|null;model?:string|null;thinking_mode?:string|null;attachments:Attachment[];skill_ids?:string[] };

export const api={
  exportArticle:(id:string,workspaceRoot:string,directory:string)=>invoke<string>("export_article",{id,workspaceRoot,directory}),
  chatgptSession:(providerId:string)=>invoke<ChatgptSession>("chatgpt_session",{providerId}),
  chatgptSignIn:(providerId:string)=>invoke<ChatgptSession>("chatgpt_sign_in",{providerId}),
  chatgptCancelSignIn:(providerId:string)=>invoke<void>("chatgpt_cancel_sign_in",{providerId}),
  chatgptRefresh:(providerId:string)=>invoke<ChatgptSession>("chatgpt_refresh",{providerId}),
  chatgptSignOut:(providerId:string)=>invoke<ChatgptSession>("chatgpt_sign_out",{providerId}),
  chatgptTestConnection:(providerId:string,model:string)=>invoke<{model:string;message:string}>("chatgpt_test_connection",{providerId,model}),
  resolveConversationPath:(workspaceRoot:string,path:string)=>invoke<ConversationMeta>("resolve_conversation_path",{workspaceRoot,path}),
  memory:(workspaceRoot:string)=>invoke<MemoryEntry[]>("list_memory",{workspaceRoot}),
  updateMemory:(workspaceRoot:string,entry:MemoryEntry)=>invoke<MemoryEntry>("update_memory",{workspaceRoot,input:{id:entry.id,expected_revision:entry.revision,title:entry.title,content:entry.content,tags:entry.tags,scope:entry.scope}}),
  deleteMemory:(workspaceRoot:string,id:string,expectedRevision:string)=>invoke<void>("remove_memory",{workspaceRoot,id,expectedRevision}),
  openMemoryFolder:(workspaceRoot:string)=>invoke<void>("open_memory_folder",{workspaceRoot}),
  updateMenu:(state:NativeMenuState)=>invoke<void>("update_app_menu",{state}),
  openWorkspaceInstructions:()=>invoke<void>("open_workspace_instructions"),
  tasks:()=>invoke<TaskView[]>("list_tasks"),
  taskRuns:(id:string)=>invoke<TaskRun[]>("task_runs",{id}),
  taskProgress:(id:string,runId:string)=>invoke<TaskProgress|null>("task_progress",{id,runId}),
  stopTask:(id:string,runId:string)=>invoke<void>("stop_task_run",{id,runId}),
  markTaskRead:(id:string,runId:string)=>invoke<void>("mark_task_read",{id,runId}),
  saveTask:(task:ScheduledTask)=>invoke<void>("save_task",{task}),
  enableTask:(id:string,enabled:boolean)=>invoke<void>("set_task_enabled",{id,enabled}),
  deleteTask:(id:string)=>invoke<void>("delete_task",{id}),
  runTask:(id:string)=>invoke<void>("run_task_now",{id}),
  settings:()=>invoke<AppSettings>("get_settings"),
  skills:()=>invoke<Skill[]>("list_skills"),
  openSkillsFolder:()=>invoke<void>("open_skills_folder"),
  defaultSkills:()=>invoke<string[]>("get_default_skills"),
  setDefaultSkills:(ids:string[])=>invoke<string[]>("set_default_skills",{ids}),
  saveSettings:(input:SettingsInput)=>invoke<AppSettings>("save_settings",{input}),
  setDefaultModel:(providerId:string,model:string,pinned:boolean)=>invoke<AppSettings>("set_default_model",{providerId,model,pinned}),
  switchWorkspace:(path:string)=>invoke<AppSettings>("switch_workspace",{path}),
  createWorkspace:(parent:string,name:string)=>invoke<AppSettings>("create_workspace",{parent,name}),
  forgetWorkspace:(path:string)=>invoke<AppSettings>("forget_workspace",{path}),
  showWorkspace:(path:string)=>revealItemInDir(path),
  workspaceStatus:(path:string)=>invoke<boolean>("workspace_status",{path}),
  exportSettings:(directory:string)=>invoke<string>("export_settings",{directory}),
  list:()=>invoke<ConversationMeta[]>("list_conversations"),
  folders:()=>invoke<FolderEntry[]>("list_conversation_folders"),
  createFolder:(parent:string,name:string)=>invoke<FolderEntry>("create_conversation_folder",{parent,name}),
  renameFolder:(path:string,name:string)=>invoke<FolderEntry>("rename_conversation_folder",{path,name}),
  deleteFolder:(path:string)=>invoke<string[]>("delete_conversation_folder",{path}),
  deleteTag:(tag:string)=>invoke<ConversationMeta[]>("delete_conversation_tag",{tag}),
  moveToFolder:(id:string,folder:string)=>invoke<Conversation>("move_conversation_to_folder",{id,folder}),
  moveFolder:(path:string,parent:string)=>invoke<FolderEntry>("move_conversation_folder",{path,parent}),
  renameConversation:(id:string,title:string)=>invoke<ConversationMeta>("rename_conversation",{id,title}),
  pinConversation:(id:string,pinned:boolean)=>invoke<ConversationMeta>("set_conversation_pinned",{id,pinned}),
  search:(query:string)=>invoke<ConversationMeta[]>("search_conversations",{query}),
  load:(id:string)=>invoke<Conversation>("load_conversation",{id}),
  create:(input:NewConversation)=>invoke<Conversation>("create_conversation",{input}),
  save:(conversation:Conversation)=>invoke<Conversation>("save_conversation",{conversation}),
  append:(id:string,input:NewMessage)=>invoke<Conversation>("append_message",{id,input}),
  archive:(id:string,archived:boolean)=>invoke<void>("set_conversation_archived",{id,archived}),
  delete:(id:string)=>invoke<void>("delete_conversation",{id}),
  fork:(id:string,messageId:string,password?:string|null,encrypted?:boolean)=>invoke<Conversation>("fork_conversation",{id,messageId,password:password||null,encrypted:encrypted??null}),
  generate:(conversationId:string,toolsEnabled=false,webToolsEnabled=false)=>invoke<Conversation>("generate_reply",{conversationId,toolsEnabled,webToolsEnabled}),
  continueReply:(conversationId:string,messageId:string,toolsEnabled=false,webToolsEnabled=false)=>invoke<Conversation>("continue_reply",{conversationId,messageId,toolsEnabled,webToolsEnabled}),
  stop:(conversationId:string)=>invoke<void>("stop_generation",{conversationId}),
  compact:(conversationId:string,messageIds:string[],providerId:string,model:string)=>invoke<Conversation>("compact_range",{conversationId,messageIds,providerId,model}),
  providerModels:(providerId:string)=>invoke<string[]>("list_provider_models",{providerId}),
  previewProviderModels:(input:ProviderInput)=>invoke<ProviderModelOption[]>("preview_provider_models",{input}),
  refreshOllamaModels:()=>invoke<ModelCatalog[]>("refresh_ollama_models"),
  modelContext:(providerId:string,model:string)=>invoke<ModelContext>("get_model_context",{providerId,model}),
  modelThinkingOptions:(providerId:string,model:string)=>invoke<ThinkingOptions>("get_model_thinking_options",{providerId,model}),
  restoreCompact:(id:string,summaryId:string)=>invoke<Conversation>("restore_compact",{id,summaryId}),
  encrypt:(id:string,password:string)=>invoke<Conversation>("encrypt_conversation",{id,password}),
  unlock:(id:string,password:string)=>invoke<Conversation>("unlock_conversation",{id,password}),
  lock:(id:string)=>invoke<void>("lock_conversation",{id}),
  lockAll:()=>invoke<void>("lock_all_conversations"),
  changePassword:(id:string,password:string)=>invoke<void>("change_conversation_password",{id,password}),
  removeEncryption:(id:string)=>invoke<Conversation>("remove_conversation_encryption",{id}),
  attach:(conversationId:string,source:string,copy=true)=>invoke<Attachment>("attach_file",{conversationId,source,copy}),
  attachImage:(conversationId:string,imageData:string,mimeType:string)=>invoke<Attachment>("attach_image",{conversationId,imageData,mimeType}),
  readImageAttachment:(conversationId:string,attachmentId:string)=>invoke<string>("read_image_attachment",{conversationId,attachmentId}),
  chooseAttachment:async()=>{const selected=await open({directory:false,multiple:false,title:translateDialog("Attach a file")});return typeof selected==="string"?selected:null},
  importConversation:(source:string)=>invoke<ConversationMeta>("import_conversation",{source}),
  exportConversation:(id:string,directory:string,decrypted:boolean)=>invoke<string>("export_conversation",{id,directory,decrypted}),
  chooseConversationFile:async()=>{const selected=await open({directory:false,multiple:false,title:translateDialog("Import Chatmark conversation"),filters:[{name:"Markdown",extensions:["md"]}]});return typeof selected==="string"?selected:null},
  chooseExportFolder:async(title="Export conversation")=>{const selected=await open({directory:true,multiple:false,title:translateDialog(title)});return typeof selected==="string"?selected:null},
  exit:()=>invoke<void>("exit_app"),
  hide:()=>invoke<void>("hide_main_window"),
  chooseWorkspace:async(current?:string,title="Open Chatmark workspace")=>{
    const selected=await open({directory:true,multiple:false,defaultPath:current,title:translateDialog(title)});
    return typeof selected==="string"?selected:null;
  },
};

export const events={
  menu:(handler:(action:MenuAction)=>void):Promise<UnlistenFn>=>listen<string>("app-menu",event=>handler(event.payload as MenuAction)),
  closeRequested:(handler:()=>void):Promise<UnlistenFn>=>listen("window-close-requested",handler),
  exitRequested:(handler:()=>void):Promise<UnlistenFn>=>listen("app-exit-requested",handler),
  generationChunk:(handler:(event:{conversation_id:string;kind:"content"|"content-reset"|"reasoning"|"reasoning-reset"|"status";delta:string})=>void):Promise<UnlistenFn>=>listen("generation-chunk",event=>handler(event.payload as {conversation_id:string;kind:"content"|"content-reset"|"reasoning"|"reasoning-reset"|"status";delta:string})),
  toolActivity:(handler:(event:ToolActivity)=>void):Promise<UnlistenFn>=>listen("tool-activity",event=>handler(event.payload as ToolActivity)),
};
