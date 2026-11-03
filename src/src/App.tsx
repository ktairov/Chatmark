import { I18nProvider, useI18n } from "./i18n";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Composer, type PendingImage } from "./Composer";
import { ConversationPasswordDialog, EncryptedBranchDialog, Modal, NewFolderDialog, SidebarFormDialog, WorkspaceDialog, type SidebarForm } from "./AppDialogs";
import { SettingsDialog } from "./SettingsDialog";
import { ConversationView } from "./ConversationView";
import { GenerationCost } from "./GenerationCost";
import { Archive, ArchiveRestore, FileText, FolderOpen, FolderPlus, LockKeyhole, UnlockKeyhole, MessageSquarePlus, Moon, PanelLeftClose, PanelLeftOpen, Pencil, Pin, Sun, Tag, Trash2, X } from "lucide-react";
import { api, events, type MenuAction, type ThinkingOptions, type Skill, type ToolActivity } from "./api";
import { appearanceVariables, resolvedMode } from "./appearance";
import { buildConversationTree, createConversationDraft, draftHasChanges, errorMessage, estimatedTokens, folderMoveDestination, visibleMessages, type AppSettings, type Attachment, type Conversation, type ConversationMeta, type FolderEntry, type Message } from "./model";
import { mergeModelCatalogs } from "./services/providerModels";
import { useConversationSearch } from "./hooks/useConversationSearch";
import { useWorkspaceHealth } from "./hooks/useWorkspaceHealth";
import { WorkspaceRecovery, WorkspaceText, type UnsavedWorkspaceText } from "./WorkspaceRecovery";
import { useScheduledTaskPolling } from "./hooks/useScheduledTaskPolling";
import { useNativeMenu } from "./hooks/useNativeMenu";
import { appMenuState, menuActionEnabled } from "./appMenu";
import { KeyboardShortcutsDialog } from "./KeyboardShortcutsDialog";
import { scrollStreamingContentIntoView } from "./streamingScroll";
import { MarkdownNavigationProvider } from "./MarkdownNavigation";
import { ArticleResultsProvider } from "./ArticleCards";
import type { ConversationLink } from "./conversationLinks";
import { useConversationEdits } from "./hooks/useConversationEdits";
import { useGenerationOperation, type GenerationOperation } from "./hooks/useGenerationOperation";
import { TagEditor, tagCatalog, tagKey, tagSearchValues } from "./TagEditor";
import { buildFolderTree, remapFolderPath } from "./SidebarTree";
import { Sidebar } from "./Sidebar";
import { ContextPanel } from "./ContextPanel";
import type { SendAction } from "./SendActions";
import { ConversationToolbox } from "./ConversationToolbox";
import { TaskDialog, TaskList } from "./ScheduledTasks";
import { TaskDetails } from "./TaskDetails";
import { scheduledTaskInstruction } from "./scheduledTaskInstruction";
import type { ScheduledTask, TaskView } from "./api";
import { ErrorToast } from "./ErrorToast";
import { useNoticeTimeout } from "./hooks/useNoticeTimeout";
import { moveChatToolsPreference, readChatToolsEnabled, readChatWebToolsEnabled, readWorkspaceState, writeChatToolsEnabled, writeChatWebToolsEnabled, writeWorkspaceState } from "./workspaceState";
import { createWorkspaceSnapshot, switchWorkspaceSnapshot, type WorkspaceSnapshot } from "./workspaceActions";
import { queueConversationChange, saveStoredConversation } from "./conversationActions";
import { createGenerationActions } from "./generationActions";
import { preferredThinkingMode, rememberThinkingMode, withPreferredThinkingMode } from "./modelThinkingPreferences";
import "./chat-header-tags.css";

const sidebarWidthKey="chatmark-sidebar-width";
const sidebarVisibleKey="chatmark-sidebar-visible";
const defaultSidebarWidth=290;
const loadSidebarWidth=()=>{const width=Number(localStorage.getItem(sidebarWidthKey));return Number.isFinite(width)&&width>=240?width:defaultSidebarWidth};
const loadSidebarVisible=()=>localStorage.getItem(sidebarVisibleKey)!=="false";
type SidebarMenuTarget={kind:"root"|"folder"|"conversation";path:string;x:number;y:number};
type TrashTarget={kind:"folder"|"conversation";path:string;name:string};
const imageTypes=new Set(["image/png","image/jpeg","image/webp","image/gif"]);
function readImage(file:File):Promise<PendingImage>{
  if(!imageTypes.has(file.type))return Promise.reject(new Error("Use a PNG, JPEG, WebP, or GIF image."));
  if(file.size>10_000_000)return Promise.reject(new Error("Image is too large (maximum 10 MB)."));
  return new Promise((resolve,reject)=>{const reader=new FileReader();reader.onerror=()=>reject(new Error("Could not read the pasted image."));reader.onload=()=>{const result=String(reader.result||"");const data=result.split(",",2)[1];if(!data){reject(new Error("Could not read the pasted image."));return}resolve({id:crypto.randomUUID(),name:file.name||"Pasted image",mimeType:file.type,data})};reader.readAsDataURL(file)});
}


export function App(){
  const [settings,setSettings]=useState<AppSettings|null>(null);
  const [settingsRevision,setSettingsRevision]=useState(0);
  const [workspaceUnavailable,setWorkspaceUnavailable]=useState(false);
  const unavailableRef=useRef(false);
  const [recoveryText,setRecoveryText]=useState<UnsavedWorkspaceText[]>([]);
  const [recoveryTextOpen,setRecoveryTextOpen]=useState(false);
  const settingsRef=useRef<AppSettings|null>(null);settingsRef.current=settings;
  const [availableModels,setAvailableModels]=useState<Record<string,string[]>>({});
  const [skills,setSkills]=useState<Skill[]>([]);
  const [nextSkillIds,setNextSkillIds]=useState<string[]>([]);
  const [skillsRevision,setSkillsRevision]=useState(0);
  const [settingsPreview,setSettingsPreview]=useState<AppSettings|null>(null);const [systemDark,setSystemDark]=useState(()=>window.matchMedia("(prefers-color-scheme: dark)").matches);
  const language=settingsPreview?.language||settings?.language||"system";
  const {t,locale}=useI18n(language);
  const [colorModeOverride,setColorModeOverride]=useState<"light"|"dark"|null>(null);
  const [items,setItems]=useState<ConversationMeta[]>([]);
  const [folders,setFolders]=useState<FolderEntry[]>([]);const [selectedFolder,setSelectedFolder]=useState("");
  const [conversation,setConversation]=useState<Conversation|null>(null);
  const [thinkingOptions,setThinkingOptions]=useState<{key:string;value:ThinkingOptions}|null>(null);
  const [modelPinning,setModelPinning]=useState(false);
  const [activeId,setActiveId]=useState(localStorage.getItem("chatmark-active-conversation")||"");
  const messagesRef=useRef<HTMLDivElement>(null);
  const pendingMessageJump=useRef<{conversationId:string;messageId:string}|null>(null);
  const [messageJumpRevision,setMessageJumpRevision]=useState(0);
  const markdownLinkSequence=useRef(0);
  const [search,setSearch]=useState(""); const searchRef=useRef<HTMLInputElement>(null);
  const [tagsOpen,setTagsOpen]=useState(false);
  const allTags=useMemo(()=>tagCatalog(items),[items]);
  const tagSearch=tagSearchValues(search);
  const selectedTags=tagSearch===null?[]:tagSearch.map(value=>allTags.find(item=>tagKey(item.name)===tagKey(value))?.name).filter((value):value is string=>!!value);
  const [archiveView,setArchiveView]=useState(false); const [settingsOpen,setSettingsOpen]=useState(false);
  const [tasksView,setTasksView]=useState(false);
  const [selectedTaskId,setSelectedTaskId]=useState<string|null>(null);
  const [taskNotice,setTaskNotice]=useState<{id:string;name:string;failed:boolean}|null>(null);
  const [exportNotice,setExportNotice]=useState<{message:string}|null>(null);
  useNoticeTimeout(taskNotice,()=>setTaskNotice(null),taskNotice?.failed);
  useNoticeTimeout(exportNotice,()=>setExportNotice(null));
  const [taskDialog,setTaskDialog]=useState<ScheduledTask|null>(null);
  const taskDirty=useRef(false);
  const taskConversationRef=useRef(conversation);
  taskConversationRef.current=conversation;
  useEffect(()=>{taskDirty.current=false;setTaskDialog(null);setTasksView(false);setSelectedTaskId(null);setTaskNotice(null);setExportNotice(null)},[settings?.workspace_root]);
  useEffect(()=>{taskDirty.current=false},[conversation?.id]);
  const [workspaceDialogOpen,setWorkspaceDialogOpen]=useState(false);
  const [shortcutsOpen,setShortcutsOpen]=useState(false);
  const [encryptDialogOpen,setEncryptDialogOpen]=useState(false);
  const [unlockTarget,setUnlockTarget]=useState<{id:string;title:string}|null>(null);
  const [lockedTarget,setLockedTarget]=useState<{id:string;title:string}|null>(null);
  const [pendingBranch,setPendingBranch]=useState<string|null>(null);
  const [folderDialogOpen,setFolderDialogOpen]=useState(false);const [folderBusy,setFolderBusy]=useState(false);
  const [sidebarMenu,setSidebarMenu]=useState<SidebarMenuTarget|null>(null);const [sidebarForm,setSidebarForm]=useState<SidebarForm|null>(null);const [trashTarget,setTrashTarget]=useState<TrashTarget|null>(null);
  const [composer,setComposer]=useState(""); const [sendAction,setSendAction]=useState<SendAction>("send"); const [busy,setBusy]=useState(false); const [error,setError]=useState("");
  const workspaceErrorHandler=useRef<((error:unknown)=>void)|null>(null);
  const reportError=useCallback((error:unknown)=>{if(workspaceErrorHandler.current)workspaceErrorHandler.current(error);else setError(errorMessage(error))},[]);
  const [toolsEnabled,setToolsEnabled]=useState(false);
  const webToolsEnabled=toolsEnabled;
  const [toolActivityByChat,setToolActivityByChat]=useState<Record<string,ToolActivity[]>>({});
  const [pendingAttachments,setPendingAttachments]=useState<Attachment[]>([]);
  const [pendingImages,setPendingImages]=useState<PendingImage[]>([]);
  const [contextOpen,setContextOpen]=useState(false); const [sidebarOpen,setSidebarOpen]=useState(loadSidebarVisible);const [sidebarWidth,setSidebarWidth]=useState(loadSidebarWidth);
  const [systemOpen,setSystemOpen]=useState(false);const [tagsDialogOpen,setTagsDialogOpen]=useState(false);const [tagsDialogTarget,setTagsDialogTarget]=useState<Conversation|null>(null);const [detailTags,setDetailTags]=useState<string[]>([]);
  const [compactSelection,setCompactSelection]=useState<string[]>([]);
  const [compactModelChoice,setCompactModelChoice]=useState<{conversationId:string;workspace:number;providerId:string;model:string}|null>(null);
  const [sortMode,setSortMode]=useState<"updated"|"created"|"title">("updated");
  const {undoSnapshot,setUndoSnapshot,editingMessage,setEditingMessage,editMessage,saveEditedMessage,deleteMessage,undoLastChange,restoreHidden,toggleContextMessage}=useConversationEdits(conversation,next=>persist(next),setError);
  const externalConsent=useRef(new Set<string>());
  const refreshingModels=useRef(false);const lastModelRefresh=useRef(0);
  const workspaceVersion=useRef(0);const loadSequence=useRef(0);const listSequence=useRef(0);
  const activeIdRef=useRef(activeId);
  const draftIdRef=useRef<string|null>(null);
  const draftInitialRef=useRef<Conversation|null>(null);
  const materializingDraftRef=useRef(new Map<string,Promise<Conversation>>());
  const skillSaves=useRef(new Map<string,Promise<Conversation|null>>());
  const generation=useGenerationOperation(workspaceVersion,activeId,activeIdRef);
  const {runningIds,hasEncryptedOperation,operationFor,streamText,streamReasoning,streamCharacters,streamStartedAt,generatingId,compacting,operationIsVisible,invalidateOperation}=generation;
  const backgroundLocks=useRef(new Map<string,Promise<void>>());
  const pendingSelectionRef=useRef<string|null>(null);
  const operationVisible=(operation:GenerationOperation)=>operationIsVisible(operation)&&(!pendingSelectionRef.current||pendingSelectionRef.current===operation.conversationId);
  const captureUnsaved=()=>{
    const texts:UnsavedWorkspaceText[]=[];
    if(composer)texts.push({title:t("Message draft"),content:composer});
    if(editingMessage)texts.push({title:t("Unsaved message edit"),content:editingMessage.content});
    if(taskDirty.current&&conversation)texts.push({title:t("Unsaved conversation"),content:`${conversation.title}\n\n${conversation.system_prompt}`});
    for(const operation of generation.snapshotOperations()){
      const content=[operation.text,operation.reasoning].filter(Boolean).join("\n\n");
      if(content)texts.push({title:items.find(item=>item.id===operation.conversationId)?.title||operation.conversationId,content,encrypted:operation.encrypted});
    }
    return texts.map(item=>({...item,encrypted:item.encrypted??conversation?.encrypted}));
  };
  const suspendWorkspace=(captured=captureUnsaved())=>{
    if(unavailableRef.current)return;
    unavailableRef.current=true;setWorkspaceUnavailable(true);
    setRecoveryText(previous=>[...previous,...captured].filter((item,index,all)=>all.findIndex(other=>other.title===item.title&&other.content===item.content)===index));invalidateOperation();workspaceVersion.current++;loadSequence.current++;listSequence.current++;
    setBusy(false);setError("");setUndoSnapshot(null);setEditingMessage(null);setTaskDialog(null);setTaskNotice(null);
    setSidebarMenu(null);setSidebarForm(null);setTrashTarget(null);setFolderDialogOpen(false);setTagsDialogOpen(false);setEncryptDialogOpen(false);setUnlockTarget(null);setPendingBranch(null);
  };
  workspaceErrorHandler.current=error=>{
    const root=settingsRef.current?.workspace_root;
    const epoch=workspaceVersion.current;
    const captured=captureUnsaved();
    if(unavailableRef.current)return;
    if(!root){setError(errorMessage(error));return}
    void api.workspaceStatus(root).then(available=>{
      if(root!==settingsRef.current?.workspace_root||epoch!==workspaceVersion.current||unavailableRef.current)return;
      if(!available)suspendWorkspace(captured);else setError(errorMessage(error));
    }).catch(()=>{if(root===settingsRef.current?.workspace_root&&epoch===workspaceVersion.current&&!unavailableRef.current)setError(errorMessage(error))});
  };
  useWorkspaceHealth(workspaceUnavailable?undefined:settings?.workspace_root,()=>suspendWorkspace());
  const chatIsEditable=(id:string)=>{if(unavailableRef.current)return false;if(!operationFor(id))return true;setError(t("Stop this conversation's generation before changing it."));return false};
  const searchMatches=useConversationSearch(tagSearch===null?search:"",workspaceUnavailable?undefined:settings?.workspace_root,reportError);
  useEffect(()=>{activeIdRef.current=activeId},[activeId]);

  useEffect(()=>{const media=window.matchMedia("(prefers-color-scheme: dark)");const update=()=>{setSystemDark(media.matches);setColorModeOverride(null)};media.addEventListener("change",update);return()=>media.removeEventListener("change",update)},[]);
  useEffect(()=>localStorage.setItem(sidebarVisibleKey,String(sidebarOpen)),[sidebarOpen]);
  useEffect(()=>localStorage.setItem(sidebarWidthKey,String(sidebarWidth)),[sidebarWidth]);
  useEffect(()=>{if(!settings?.workspace_root||workspaceUnavailable)return;let cancelled=false;void api.skills().then(value=>{if(!cancelled)setSkills(value)}).catch(error=>{if(!cancelled)reportError(error)});return()=>{cancelled=true}},[settings?.workspace_root,skillsRevision,workspaceUnavailable]);
  useEffect(()=>setNextSkillIds([]),[conversation?.id]);
  useEffect(()=>{setToolsEnabled(settings?.workspace_root&&conversation?.id?(readChatToolsEnabled(settings.workspace_root,conversation.id)||readChatWebToolsEnabled(settings.workspace_root,conversation.id)):false)},[settings?.workspace_root,conversation?.id]);
  useEffect(()=>{const unlisten=events.toolActivity(event=>{if(event.workspace_root!==settingsRef.current?.workspace_root)return;if(event.name==="create_article"&&event.status==="completed")void refreshList(workspaceVersion.current).catch(reportError);const operation=operationFor(event.conversation_id);if(operation)operation.toolMessageId=event.message_id;setToolActivityByChat(current=>{const previous=current[event.conversation_id]||[];const index=previous.findIndex(item=>item.call_id===event.call_id);const next=index<0?[...previous,event].slice(-25):previous.map((item,position)=>position===index?event:item);return {...current,[event.conversation_id]:next}})});return()=>{void unlisten.then(fn=>fn())}},[]);
  const clearToolActivity=(id:string)=>setToolActivityByChat(current=>({...current,[id]:[]}));
  useEffect(()=>{if(settings?.workspace_root)writeWorkspaceState(settings.workspace_root,{activeId,folder:selectedFolder,archive:archiveView})},[settings?.workspace_root,activeId,selectedFolder,archiveView]);

  const refresh=useCallback(async(preferred?:string|null)=>{
    const workspace=workspaceVersion.current;const sequence=++listSequence.current;const selection=loadSequence.current;
    const [list,nextFolders]=await Promise.all([api.list(),api.folders()]);
    if(workspace!==workspaceVersion.current||sequence!==listSequence.current)return;
    setItems(list);setFolders(nextFolders);
    if(selection!==loadSequence.current)return;
    const requested=preferred===undefined?activeIdRef.current:preferred||"";
    if(requested===draftIdRef.current)return;
    const target=list.some(item=>item.id===requested)?requested:list.find(item=>!item.archived)?.id;
    const request=++loadSequence.current;
    if(target){try{const loaded=await api.load(target);if(workspace!==workspaceVersion.current||request!==loadSequence.current)return;activeIdRef.current=target;setConversation(withPreferredThinkingMode(loaded));setLockedTarget(null);setActiveId(target);localStorage.setItem("chatmark-active-conversation",target)}catch{if(workspace===workspaceVersion.current&&request===loadSequence.current){const meta=list.find(item=>item.id===target);setConversation(null);setLockedTarget(meta?.encrypted?{id:target,title:meta.title}:null);activeIdRef.current=target;setActiveId(target);localStorage.setItem("chatmark-active-conversation",target)}}}
    else{activeIdRef.current="";setConversation(null);setLockedTarget(null);setActiveId("");localStorage.removeItem("chatmark-active-conversation")}
  },[]);
  const refreshList=useCallback(async(workspace:number)=>{
    const sequence=++listSequence.current;
    const [list,nextFolders]=await Promise.all([api.list(),api.folders()]);
    if(workspace===workspaceVersion.current&&sequence===listSequence.current){setItems(list);setFolders(nextFolders)}
  },[]);
  const handleTaskUpdate=(next:TaskView[],previous:TaskView[])=>{
    const notification=next.find(task=>task.last_run?.finished_at&&["completed","failed"].includes(task.last_run.status)&&previous.find(old=>old.id===task.id)?.last_run?.finished_at!==task.last_run.finished_at);
    if(notification&&!(tasksView&&selectedTaskId===notification.id))setTaskNotice({id:notification.id,name:notification.name,failed:notification.last_run?.status==="failed"});
    const changed=next.some(task=>task.last_run?.finished_at&&previous.find(old=>old.id===task.id)?.last_run?.finished_at!==task.last_run.finished_at);
    if(!changed)return;
    const workspace=workspaceVersion.current;
    void refreshList(workspace).catch(reportError);
    const selected=taskConversationRef.current;
    if(!selected||taskDirty.current||editingMessage||busy||operationFor(selected.id))return;
    if(!next.some(task=>task.conversation_id===selected.id&&task.last_run?.finished_at&&previous.find(old=>old.id===task.id)?.last_run?.finished_at!==task.last_run.finished_at))return;
    const selection=loadSequence.current;
    void api.load(selected.id).then(loaded=>{if(workspace===workspaceVersion.current&&selection===loadSequence.current&&activeIdRef.current===selected.id&&taskConversationRef.current===selected&&!taskDirty.current&&!operationFor(selected.id))setConversation(withPreferredThinkingMode(loaded))}).catch(reportError);
  };
  const {tasks,refreshTasks}=useScheduledTaskPolling(workspaceUnavailable?undefined:settings?.workspace_root,handleTaskUpdate,reportError);
  const scheduledBusy=tasks.some(task=>task.conversation_id===activeId&&task.last_run?.status==="running");
  const allRunningIds=new Set([...runningIds,...tasks.filter(task=>task.last_run?.status==="running").map(task=>task.conversation_id)]);
  const scheduleCurrent=async()=>{
    if(!conversation||conversation.archived||conversation.encrypted||operationFor(conversation.id)||scheduledBusy)return;
    if(!conversation.default_provider||!conversation.default_model){setError(t("Choose a provider and model before scheduling a task."));return}
    const workspace=workspaceVersion.current;
    try{const saved=await saveStored(conversation);if(workspace!==workspaceVersion.current||activeIdRef.current!==saved.id)return;taskDirty.current=false;setConversation(saved);void refreshList(workspace).catch(reportError);
      setTaskDialog({id:crypto.randomUUID(),name:saved.title,conversation_id:saved.id,...scheduledTaskInstruction(saved,composer,nextSkillIds),provider_id:saved.default_provider!,model:saved.default_model!,thinking_mode:saved.thinking_mode,files_enabled:toolsEnabled,web_enabled:webToolsEnabled,enabled:true,schedule:{frequency:"daily",time:"09:00",days:[1,2,3,4,5]},created_at:"",updated_at:""});
    }catch(error){reportError(error)}
  };
  const refreshModels=useCallback(async(source:AppSettings|null=settings)=>{
    if(!source||refreshingModels.current||Date.now()-lastModelRefresh.current<5_000)return;
    refreshingModels.current=true;
    try{const catalogs=await api.refreshOllamaModels();if(settingsRef.current)setAvailableModels(mergeModelCatalogs(settingsRef.current,source,catalogs))}
    catch{/* A discovery failure leaves the saved selection intact. */}
    finally{lastModelRefresh.current=Date.now();refreshingModels.current=false}
  },[settings]);
  useEffect(()=>{
    let cancelled=false;const workspace=workspaceVersion.current;const request=++loadSequence.current;
    void(async()=>{
      const storedSettings=await api.settings();
      if(cancelled||workspace!==workspaceVersion.current)return;
      if(!storedSettings.workspace_root||!await api.workspaceStatus(storedSettings.workspace_root)){
        if(!cancelled&&workspace===workspaceVersion.current){setSettings(storedSettings);suspendWorkspace();}
        return;
      }
      const saved=readWorkspaceState(storedSettings.workspace_root);
      activeIdRef.current=saved.activeId||localStorage.getItem("chatmark-active-conversation")||"";
      const [list,nextFolders]=await Promise.all([api.list(),api.folders()]);
      if(cancelled||workspace!==workspaceVersion.current)return;
      setSettings(storedSettings);setItems(list);setFolders(nextFolders);setActiveId(saved.activeId);setSelectedFolder(saved.folder);setArchiveView(saved.archive);
      void refreshModels(storedSettings);
      const target=list.find(item=>item.id===activeIdRef.current)||list.find(item=>!item.archived);
      if(!target||request!==loadSequence.current){if(!target){activeIdRef.current="";setActiveId("")}return}
      activeIdRef.current=target.id;setActiveId(target.id);localStorage.setItem("chatmark-active-conversation",target.id);
      if(target.encrypted)setLockedTarget({id:target.id,title:target.title});
      else{const loaded=await api.load(target.id);if(!cancelled&&workspace===workspaceVersion.current&&request===loadSequence.current)setConversation(withPreferredThinkingMode(loaded))}
    })().catch(async e=>{if(!cancelled&&workspace===workspaceVersion.current){setSettings(await api.settings().catch(()=>null));reportError(e)}});
    return()=>{cancelled=true};
  },[]);
  const select=async(id:string,messageId?:string|null,resolvedMeta?:ConversationMeta)=>{
    const targetMeta=resolvedMeta?.id===id?resolvedMeta:items.find(item=>item.id===id);
    if(targetMeta)setSelectedFolder(targetMeta.folder);
    pendingSelectionRef.current=id;
    if(id!==conversation?.id){setUndoSnapshot(null);setEditingMessage(null);setCompactSelection([])}
    pendingMessageJump.current=messageId?{conversationId:id,messageId}:null;
    const workspace=workspaceVersion.current;const request=++loadSequence.current;
    const current=()=>workspace===workspaceVersion.current&&request===loadSequence.current;
    setBusy(true);
    try{
      if(conversation?.encrypted&&conversation.id!==id){if(!operationFor(conversation.id))await api.lock(conversation.id);clearToolActivity(conversation.id);setConversation(null)}
      if(!current())return;
      const backgroundLock=backgroundLocks.current.get(id);
      if(backgroundLock)await backgroundLock;
      if(!current())return;
      let loaded:Conversation;
      try{loaded=await api.load(id)}catch(error){if(!current())return;const meta=resolvedMeta?.id===id?resolvedMeta:items.find(item=>item.id===id);if(!meta?.encrypted)throw error;draftIdRef.current=null;draftInitialRef.current=null;activeIdRef.current=id;setActiveId(id);setConversation(null);setComposer("");setPendingAttachments([]);setPendingImages([]);setLockedTarget({id,title:meta.title});localStorage.setItem("chatmark-active-conversation",id);return}
      if(!current())return;
      setSelectedFolder(loaded.folder);
      draftIdRef.current=null;draftInitialRef.current=null;
      activeIdRef.current=id;setConversation(withPreferredThinkingMode(loaded));setLockedTarget(null);setActiveId(id);setComposer("");setPendingAttachments([]);setPendingImages([]);localStorage.setItem("chatmark-active-conversation",id);
      if(messageId)setMessageJumpRevision(value=>value+1);
    }catch(e){if(current())setError(errorMessage(e))}finally{if(current()){pendingSelectionRef.current=null;setBusy(false)}}
  };
  const saveStored=async(next:Conversation):Promise<Conversation>=>{
    if(draftIdRef.current!==next.id)return saveStoredConversation(next,draftIdRef.current,materializingDraftRef.current);
    if(materializingDraftRef.current.has(next.id))return saveStoredConversation(next,draftIdRef.current,materializingDraftRef.current);
    const draftId=next.id;
    const saved=await saveStoredConversation(next,draftId,materializingDraftRef.current);
    if(settings?.workspace_root&&toolsEnabled){writeChatToolsEnabled(settings.workspace_root,draftId,true)}
    if(settings?.workspace_root&&webToolsEnabled){writeChatWebToolsEnabled(settings.workspace_root,draftId,true)}
    if(settings?.workspace_root)moveChatToolsPreference(settings.workspace_root,draftId,saved.id);
    if(draftIdRef.current===draftId){draftIdRef.current=null;draftInitialRef.current=null;if(activeIdRef.current===draftId){activeIdRef.current=saved.id;setActiveId(saved.id);setConversation(saved);localStorage.setItem("chatmark-active-conversation",saved.id)}}
    return saved;
  };
  const changePermanentSkill=async(id:string,remove=false)=>{
    if(!conversation||!chatIsEditable(conversation.id))return;
    const source=conversation;
    const workspace=workspaceVersion.current;
    const selection=loadSequence.current;
    const current=()=>workspace===workspaceVersion.current&&selection===loadSequence.current&&activeIdRef.current===source.id;
    const change=(base:Conversation)=>{
      const ids=base.context.skill_ids||[];
      return {...base,context:{...base.context,skill_ids:remove||ids.includes(id)?ids.filter(value=>value!==id):[...ids,id]}};
    };
    const apply=(saved:Conversation)=>{
      if(!current())return;
      setConversation(saved);
      setNextSkillIds(ids=>remove||saved.context.skill_ids?.includes(id)?ids.filter(value=>value!==id):[...ids.filter(value=>value!==id),id]);
    };
    if(draftIdRef.current===source.id){apply(change(source));return}
    const key=JSON.stringify([workspace,source.id]);
    setBusy(true);
    try{
      const saved=await queueConversationChange(skillSaves.current,key,source,change,current);
      if(saved)apply(saved);
    }catch(error){if(current())setError(errorMessage(error))}
    finally{if(!skillSaves.current.has(key)&&workspace===workspaceVersion.current)setBusy(false)}
  };
  const toggleEncryption=async()=>{if(!conversation)return;if(operationFor(conversation.id)){setError(t("Stop this conversation's generation before changing encryption."));return}if(conversation.encrypted){try{await api.lock(conversation.id);clearToolActivity(conversation.id);externalConsent.current.clear();setConversation(null);setUndoSnapshot(null);setEditingMessage(null);setComposer("");setPendingAttachments([]);setPendingImages([]);setCompactSelection([]);setLockedTarget({id:conversation.id,title:conversation.title})}catch(e){setError(errorMessage(e))}return}setEncryptDialogOpen(true)};
  const encryptConversation=async(password:string)=>{if(!conversation)throw new Error("No conversation selected.");if(!chatIsEditable(conversation.id))return;const stored=await saveStored(conversation);const secured=await api.encrypt(stored.id,password);setUndoSnapshot(null);setConversation(secured);setLockedTarget(null);setEncryptDialogOpen(false);await refresh(secured.id)};
  const unlockConversation=async(password:string)=>{if(!unlockTarget)return;const target=unlockTarget;const loaded=await api.unlock(target.id,password);draftIdRef.current=null;draftInitialRef.current=null;activeIdRef.current=target.id;setActiveId(target.id);setConversation(withPreferredThinkingMode(loaded));setLockedTarget(null);localStorage.setItem("chatmark-active-conversation",target.id);setUnlockTarget(null)};
  const createAtFolder=useCallback(async(folder:string)=>{
    const workspace=workspaceVersion.current;
    const previous=conversation;
    let defaults:string[];
    try{defaults=await api.defaultSkills()}catch(error){setError(errorMessage(error));return}
    if(workspace!==workspaceVersion.current)return;
    if(previous?.encrypted&&!operationFor(previous.id)){
      try{await api.lock(previous.id);clearToolActivity(previous.id)}catch(error){setError(errorMessage(error));return}
    }
    if(workspace!==workspaceVersion.current)return;
    const draft=withPreferredThinkingMode(createConversationDraft(settings,folder,selectedTags));
    draft.context.skill_ids=defaults;
    if(settings?.workspace_root){
      writeChatToolsEnabled(settings.workspace_root,draft.id,true);
      writeChatWebToolsEnabled(settings.workspace_root,draft.id,true);
    }
    setToolsEnabled(true);
    setSendAction("send");
    draftIdRef.current=draft.id;draftInitialRef.current=draft;activeIdRef.current=draft.id;loadSequence.current++;
    setConversation(draft);setLockedTarget(null);setActiveId(draft.id);setComposer("");setPendingAttachments([]);setPendingImages([]);setUndoSnapshot(null);setEditingMessage(null);setCompactSelection([]);setSelectedFolder(folder);setArchiveView(false);localStorage.removeItem("chatmark-active-conversation");
  },[settings,selectedTags,conversation,operationFor]);
  const create=useCallback(async()=>createAtFolder(archiveView?"":selectedFolder),[createAtFolder,archiveView,selectedFolder]);
  const pinModel=async(providerId:string,model:string,pinned:boolean)=>{if(modelPinning)return;setModelPinning(true);try{setSettings(await api.setDefaultModel(providerId,model,pinned))}catch(e){setError(errorMessage(e))}finally{setModelPinning(false)}};
  const createFolder=async(name:string)=>{setFolderBusy(true);try{const folder=await api.createFolder(selectedFolder,name);setSelectedFolder(folder.path);setArchiveView(false);setFolderDialogOpen(false);await refresh()}catch(e){setError(errorMessage(e))}finally{setFolderBusy(false)}};
  const moveByDrop=async(id:string,folder:string)=>{const item=items.find(value=>value.id===id);if(!item||item.archived||item.folder===folder||!chatIsEditable(id))return;setBusy(true);try{const moved=await api.moveToFolder(id,folder);if(conversation?.id===id)setConversation(moved);await refresh(id)}catch(e){setError(errorMessage(e))}finally{setBusy(false)}};
  const moveFolderByDrop=async(path:string,parent:string)=>{if(!folderMoveDestination(path,parent))return;if(items.some(item=>(item.folder===path||item.folder.startsWith(`${path}/`))&&operationFor(item.id))){setError(t("Stop generation in this folder before moving it."));return}setBusy(true);try{const moved=await api.moveFolder(path,parent);setSelectedFolder(current=>remapFolderPath(current,path,moved.path));await refresh(activeId)}catch(e){setError(errorMessage(e))}finally{setBusy(false)}};
  const showConversationMenu=(event:React.MouseEvent,id:string)=>{event.preventDefault();event.stopPropagation();setSidebarMenu({kind:"conversation",path:id,x:event.clientX,y:event.clientY})};
  const showFolderMenu=(event:React.MouseEvent,path:string)=>{event.preventDefault();event.stopPropagation();setSelectedFolder(path);setSidebarMenu({kind:"folder",path,x:event.clientX,y:event.clientY})};
  const showRootMenu=(event:React.MouseEvent)=>{event.preventDefault();event.stopPropagation();setSelectedFolder("");setSidebarMenu({kind:"root",path:"",x:event.clientX,y:event.clientY})};
  const submitSidebarForm=async(value:string)=>{if(!sidebarForm)return;if((sidebarForm.operation==="rename-conversation"||sidebarForm.operation==="move-conversation")&&!chatIsEditable(sidebarForm.path))return;if(sidebarForm.operation==="rename-conversation"&&items.find(item=>item.id===sidebarForm.path)?.archived){setSidebarForm(null);return}setBusy(true);try{if(draftIdRef.current===sidebarForm.path&&conversation){if(!await persist({...conversation,...(sidebarForm.operation==="rename-conversation"?{title:value}:{folder:value})}))return}else if(sidebarForm.operation==="rename-conversation"){await api.renameConversation(sidebarForm.path,value);await refresh(sidebarForm.path)}else if(sidebarForm.operation==="move-conversation"){await moveByDrop(sidebarForm.path,value)}else{const renamed=await api.renameFolder(sidebarForm.path,value);setSelectedFolder(current=>remapFolderPath(current,sidebarForm.path,renamed.path));await refresh(activeId)}setSidebarForm(null)}catch(e){setError(errorMessage(e))}finally{setBusy(false)}};
  const togglePinnedFromMenu=async(id:string)=>{const item=items.find(value=>value.id===id);if(!item||item.archived||!chatIsEditable(id))return;try{await api.pinConversation(id,!item.pinned);await refresh(activeId)}catch(e){setError(errorMessage(e))}finally{setSidebarMenu(null)}};
  const toggleCurrentPinned=async()=>{if(!conversation||conversation.archived||!chatIsEditable(conversation.id))return;try{const stored=draftIdRef.current===conversation.id?await saveStored(conversation):conversation;const updated=await api.pinConversation(stored.id,!stored.pinned);setConversation(current=>current?.id===updated.id?{...current,pinned:updated.pinned}:current);await refresh(stored.id)}catch(e){setError(errorMessage(e))}};
  const openTagDialog=async(id?:string)=>{try{const target=id&&id!==conversation?.id?await api.load(id):conversation;if(!target||target.archived)return;setTagsDialogTarget(target);setDetailTags([...target.tags]);setTagsDialogOpen(true)}catch(e){setError(errorMessage(e))}};
  const archiveFromMenu=async(id:string)=>{const item=items.find(value=>value.id===id);if(!item||!chatIsEditable(id))return;try{await api.archive(id,!item.archived);const wasActive=conversation?.id===id;if(wasActive){if(conversation.encrypted)await api.lock(id);setConversation(null);setActiveId("")}await refresh(wasActive?null:activeId)}catch(e){setError(errorMessage(e))}finally{setSidebarMenu(null)}};
  const confirmTrash=async()=>{if(!trashTarget)return;if(trashTarget.kind==="conversation"&&!chatIsEditable(trashTarget.path))return;if(trashTarget.kind==="folder"&&items.some(item=>(item.folder===trashTarget.path||item.folder.startsWith(`${trashTarget.path}/`))&&operationFor(item.id))){setError(t("Stop generation in this folder before deleting it."));return}setBusy(true);try{if(trashTarget.kind==="conversation"){if(draftIdRef.current===trashTarget.path){draftIdRef.current=null;draftInitialRef.current=null}else await api.delete(trashTarget.path);if(conversation?.id===trashTarget.path){setConversation(null);setActiveId("")}}else{const removed=await api.deleteFolder(trashTarget.path);setSelectedFolder(current=>current===trashTarget.path||current.startsWith(`${trashTarget.path}/`)?"":current);if(conversation&&removed.includes(conversation.id)){setConversation(null);setActiveId("")}}setTrashTarget(null);await refresh()}catch(e){setError(errorMessage(e))}finally{setBusy(false)}};
const deleteTag=async(tag:string)=>{if(runningIds.size){setError(t("Stop active generations before deleting a tag across the workspace."));return}if(!window.confirm(t("Delete tag “{value0}” from every conversation in this workspace? Conversation text will not be deleted.",{value0:tag})))return;setBusy(true);try{const changed=await api.deleteTag(tag);const byId=new Map(changed.map(item=>[item.id,item]));setItems(current=>current.map(item=>byId.get(item.id)||item));setConversation(current=>{const meta=current&&byId.get(current.id);return current&&meta?{...current,tags:meta.tags,updated_at:meta.updated_at}:current});setSearch("")}catch(e){setError(errorMessage(e))}finally{setBusy(false)}};
  const finishWorkspaceSwitch=(snapshot:WorkspaceSnapshot)=>{
    unavailableRef.current=false;setWorkspaceUnavailable(false);setError("");
    taskDirty.current=false;setNextSkillIds([]);
    setRecoveryText(current=>current.filter(item=>!item.encrypted));setRecoveryTextOpen(false);
    const {settings:next,conversations:list,folders:nextFolders,active:target,loaded,selectedFolder,archiveView:nextArchiveView}=snapshot;
    invalidateOperation();workspaceVersion.current++;loadSequence.current++;listSequence.current++;
    activeIdRef.current=target?.id||"";
    draftIdRef.current=null;draftInitialRef.current=null;
    setSettings(next);setAvailableModels({});setItems(list);setFolders(nextFolders);setConversation(loaded?withPreferredThinkingMode(loaded):null);setComposer("");setPendingAttachments([]);setPendingImages([]);setLockedTarget(target?.encrypted?{id:target.id,title:target.title}:null);setActiveId(target?.id||"");setSelectedFolder(selectedFolder);setArchiveView(nextArchiveView);setSearch("");setUndoSnapshot(null);setEditingMessage(null);setCompactSelection([]);setToolActivityByChat({});externalConsent.current.clear();
    if(target)localStorage.setItem("chatmark-active-conversation",target.id);else localStorage.removeItem("chatmark-active-conversation");
    setWorkspaceDialogOpen(false);
  };
  const switchWorkspace=async(path:string)=>{if(!path||(path===settings?.workspace_root&&!unavailableRef.current))return;const retry=unavailableRef.current&&path===settings?.workspace_root;const draft={id:conversation?.id,text:composer,images:pendingImages,attachments:pendingAttachments,skills:nextSkillIds};invalidateOperation();setBusy(true);workspaceVersion.current++;loadSequence.current++;listSequence.current++;try{const snapshot=await switchWorkspaceSnapshot(path,settings?.workspace_root);finishWorkspaceSwitch(snapshot);if(retry&&snapshot.loaded?.id===draft.id){setComposer(draft.text);setPendingImages(draft.images);setPendingAttachments(draft.attachments);setNextSkillIds(draft.skills)}}catch(e){setError(errorMessage(e))}finally{setBusy(false)}};
  const openWorkspace=async(path:string)=>{const chosen=path||await api.chooseWorkspace(unavailableRef.current?undefined:settings?.workspace_root);if(chosen)await switchWorkspace(chosen)};
  const createWorkspace=async(parent:string,name:string)=>{invalidateOperation();setBusy(true);workspaceVersion.current++;loadSequence.current++;listSequence.current++;try{finishWorkspaceSwitch(await createWorkspaceSnapshot(parent,name,settings?.workspace_root))}catch(e){setError(errorMessage(e))}finally{setBusy(false)}};
  const forgetWorkspace=async(path:string)=>{try{const next=await api.forgetWorkspace(path);setSettings(next);if(!next.workspace_root){setItems([]);setFolders([]);setConversation(null);setActiveId("");activeIdRef.current="";draftIdRef.current=null;setSelectedFolder("")}}catch(e){setError(errorMessage(e))}};
  const showWorkspace=async(path:string)=>{try{await api.showWorkspace(path)}catch(e){setError(errorMessage(e))}};
  const persist=async(next:Conversation)=>{if(!chatIsEditable(next.id))return false;if(draftIdRef.current===next.id&&draftInitialRef.current&&!draftHasChanges(draftInitialRef.current,next)){setConversation(next);return true}setBusy(true);try{const saved=await saveStored(next);taskDirty.current=false;if(activeIdRef.current===saved.id)setConversation(saved);await refresh(activeIdRef.current===saved.id?saved.id:activeIdRef.current);return true}catch(e){setError(errorMessage(e));return false}finally{setBusy(false)}};
  const allowExternal=(target:Conversation,providerId=target.default_provider)=>{const destination=settings?.providers.find(item=>item.id===providerId);if(!target.encrypted||!destination||destination.local)return true;const key=JSON.stringify([settings?.workspace_root,target.id,destination.id]);if(externalConsent.current.has(key))return true;const allowed=window.confirm(t("This encrypted conversation will be decrypted in memory and its active context sent to {value0}. Continue?",{value0:destination.name}));if(allowed)externalConsent.current.add(key);return allowed};
  const generationActions=createGenerationActions({
    conversation,busy,outgoing:{text:composer,attachments:pendingAttachments,images:pendingImages,skillIds:nextSkillIds},
    tools:{files:toolsEnabled,web:webToolsEnabled},operations:generation,allowExternal,saveStored,refreshList,
    backgroundLocks:backgroundLocks.current,
    view:{
      activeId:()=>activeIdRef.current,isVisible:operationVisible,showConversation:setConversation,
      clearDraft:()=>{setComposer("");setPendingAttachments([]);setPendingImages([])},
      restoreDraft:draft=>{setComposer(draft.text);setPendingAttachments(draft.attachments);setPendingImages(draft.images)},
      clearOneOffSkills:()=>setNextSkillIds([]),
      resetCompact:()=>{setCompactSelection([]);setCompactModelChoice(null)},
      clearToolActivity,showError:reportError,
    },
  });
  const {send,generateFor,continueResponse,stop}=generationActions;
  const pasteImage=(event:React.ClipboardEvent<HTMLTextAreaElement>)=>{const files=Array.from(event.clipboardData.items).filter(item=>item.kind==="file"&&item.type.startsWith("image/")).map(item=>item.getAsFile()).filter((file):file is File=>!!file);if(!files.length)return;event.preventDefault();const targetId=conversation?.id;const text=event.clipboardData.getData("text/plain");if(text)setComposer(current=>current+text);void Promise.all(files.map(readImage)).then(images=>{if(activeIdRef.current===targetId)setPendingImages(current=>[...current,...images])}).catch(error=>setError(errorMessage(error)))};
  const attach=async()=>{
    if(!conversation)return;
    const workspace=workspaceVersion.current;
    const selection=loadSequence.current;
    let targetId=conversation.id;
    const current=()=>workspace===workspaceVersion.current&&selection===loadSequence.current&&activeIdRef.current===targetId;
    try{
      const source=await api.chooseAttachment();
      if(!source||!current())return;
      const wasDraft=draftIdRef.current===targetId;
      const stored=wasDraft?await saveStored(conversation):conversation;
      targetId=stored.id;
      if(!current())return;
      const attachment=await api.attach(stored.id,source,true);
      if(!current())return;
      setPendingAttachments(items=>[...items,attachment]);
      if(wasDraft)await refresh(stored.id);
    }catch(e){if(current())setError(errorMessage(e))}
  };
  const addReference=(source:ConversationMeta,message?:Message)=>{setPendingAttachments(current=>[...current,{id:crypto.randomUUID(),name:message?`${source.title} · ${message.role}: ${message.content.replace(/\s+/g," ").slice(0,50)}`:source.title,kind:message?"message":"conversation",path:message?`${source.id}/${message.id}`:source.id,copied:false}])};
  const selectedCompactOperation=conversation&&operationFor(conversation.id)?.kind==="compact"?operationFor(conversation.id):null;
  const visibleCompactSelection=selectedCompactOperation?.compactSelection||compactSelection;
  const selectedCompactChoice=compactModelChoice?.conversationId===conversation?.id&&compactModelChoice?.workspace===workspaceVersion.current?compactModelChoice:null;
  const compactProviderId=selectedCompactOperation?.providerId??selectedCompactChoice?.providerId??conversation?.default_provider??settings?.default_provider??null;
  const compactProvider=settings?.providers.find(item=>item.id===compactProviderId);
  const compactModel=selectedCompactOperation?.model??selectedCompactChoice?.model??(compactProviderId===conversation?.default_provider?conversation?.default_model:null)??compactProvider?.default_model??(compactProviderId===settings?.default_provider?settings.default_model:null);
  const compactSelectedMessages=conversation?conversation.messages.filter(message=>visibleCompactSelection.includes(message.id)):[];
  const compactEstimatedTokens=Math.ceil(compactSelectedMessages.reduce((total,message)=>total+message.content.length,0)/4);
  const selectForCompact=(id:string)=>{if(compacting)return;if(compactSelection.length!==1)setCompactModelChoice(null);const active=conversation?visibleMessages(conversation):[];setCompactSelection(current=>{if(current.length!==1)return[id];const from=active.findIndex(message=>message.id===current[0]);const to=active.findIndex(message=>message.id===id);if(from<0||to<0)return[id];const [start,end]=from<to?[from,to]:[to,from];return active.slice(start,end+1).map(message=>message.id)})};
  const compact=()=>generationActions.compact({ids:compactSelection,providerId:compactProviderId,model:compactModel,ready:compactThinkingReady});
  const createBranch=async(messageId:string,encrypted:boolean,password:string|null)=>{if(!conversation)throw new Error("No conversation selected.");if(!chatIsEditable(conversation.id))return;const source=conversation;const fork=await api.fork(source.id,messageId,password,encrypted);setPendingBranch(null);try{if(source.encrypted)await api.lock(source.id);await refresh(fork.id)}catch(e){setError(errorMessage(e))}};
  const forkAt=(messageId:string)=>{if(!conversation)return;if(conversation.encrypted){setPendingBranch(messageId);return}void createBranch(messageId,false,null).catch(e=>setError(errorMessage(e)))};
  const activateSendAction=()=>{if(!conversation||busy||operationFor(conversation.id))return;if(sendAction==="send-only"){void send(false);return}if(!thinkingCanGenerate)return;if(sendAction==="send"){void send();return}if(!conversation.default_provider||!conversation.default_model)return;const latest=[...visibleMessages(conversation)].reverse().find(message=>message.role==="user"||message.role==="assistant");if(!latest)return;if(latest.role==="user")void generateFor(conversation);else void continueResponse(latest)};
  const regenerate=async(message:Message)=>{if(!conversation||busy||!chatIsEditable(conversation.id)||!allowExternal(conversation))return;const source=conversation;const workspace=workspaceVersion.current;const selection=loadSequence.current;const next={...source,messages:source.messages.map(item=>item.id===message.id?{...item,state:"excluded" as const}:item)};try{const saved=await api.save(next);if(workspace!==workspaceVersion.current||selection!==loadSequence.current||activeIdRef.current!==source.id)return;setConversation(saved);await generateFor(saved)}catch(e){if(workspace===workspaceVersion.current&&selection===loadSequence.current)setError(errorMessage(e))}};
  const changePassword=async()=>{if(!conversation||!chatIsEditable(conversation.id))return;const password=window.prompt(t("New conversation password"));if(!password)return;const confirmation=window.prompt(t("Confirm the new password"));if(password!==confirmation){setError(t("Passwords do not match."));return}try{await api.changePassword(conversation.id,password);setUndoSnapshot(null)}catch(e){setError(errorMessage(e))}};
  const removeEncryption=async()=>{if(!conversation||!chatIsEditable(conversation.id)||!window.confirm(t("Remove encryption from this conversation and its Markdown body?")))return;try{const updated=await api.removeEncryption(conversation.id);setUndoSnapshot(null);setConversation(updated);await refresh(updated.id)}catch(e){setError(errorMessage(e))}};
  const importChat=async()=>{try{const source=await api.chooseConversationFile();if(!source)return;const imported=await api.importConversation(source);await refresh(imported.id)}catch(e){setError(errorMessage(e))}};
  const exportChat=async()=>{if(!conversation){setError(t("Select a conversation to export."));return}if(conversation.archived){setError(t("Restore the conversation before exporting."));return}try{const directory=await api.chooseExportFolder();if(!directory)return;let decrypted=false;if(conversation.encrypted){decrypted=window.confirm(t("Export a decrypted Markdown copy? Cancel exports the encrypted file unchanged."))}const stored=draftIdRef.current===conversation.id?await saveStored(conversation):conversation;const destination=await api.exportConversation(stored.id,directory,decrypted);if(stored.id!==conversation.id)await refresh(stored.id);setExportNotice({message:t("Exported to {value0}",{value0:destination})})}catch(e){setError(errorMessage(e))}};
  const archive=useCallback(async()=>{if(!conversation&&!lockedTarget){setError(t("Select a conversation to archive or restore."));return}if(conversation&&!chatIsEditable(conversation.id))return;if(conversation&&draftIdRef.current===conversation.id&&!conversation.messages.length){setError(t("Send a message before archiving this conversation."));return}try{const meta=lockedTarget?items.find(item=>item.id===lockedTarget.id):null;const stored=conversation?(draftIdRef.current===conversation.id?await saveStored(conversation):conversation):null;const id=stored?.id||lockedTarget!.id;await api.archive(id,!(stored?.archived??meta?.archived??false));if(stored?.encrypted)await api.lock(id);setConversation(null);setLockedTarget(null);setActiveId("");await refresh(null)}catch(e){setError(errorMessage(e))}},[conversation,lockedTarget,items,refresh,operationFor]);
  const menuTask=tasksView?tasks.find(task=>task.id===selectedTaskId):undefined;
  const menuModalOpen=!!(settingsOpen||workspaceDialogOpen||shortcutsOpen||taskDialog||folderDialogOpen||sidebarForm||trashTarget||encryptDialogOpen||unlockTarget||tagsDialogOpen||tagsOpen||pendingBranch);
  const nativeMenuState=appMenuState({settings:settings?{...settings,language:locale}:null,workspaceAvailable:!workspaceUnavailable&&!!settings?.workspace_root,conversation,locked:lockedTarget?items.find(item=>item.id===lockedTarget.id)||null:null,task:menuTask,busy:busy||menuModalOpen,conversationRunning:allRunningIds.has(activeId),workspaceRunning:allRunningIds.size>0,sidebarOpen,contextOpen,systemOpen,tasksView});
  useNativeMenu({...nativeMenuState,shortcuts_suspended:nativeMenuState.shortcuts_suspended||!!editingMessage},reportError);
  const menuTaskAction=async(execute:()=>Promise<void>)=>{
    const workspace=workspaceVersion.current;
    setBusy(true);
    try{await execute();if(workspace===workspaceVersion.current)refreshTasks()}catch(error){if(workspace===workspaceVersion.current)reportError(error)}finally{if(workspace===workspaceVersion.current)setBusy(false)}
  };
  const menu=(action:MenuAction)=>{
    if(!menuActionEnabled(action,nativeMenuState))return;
    if(action.startsWith("chatmark.workspace.recent:")){void openWorkspace(action.slice("chatmark.workspace.recent:".length));return}
    switch(action){
      case "chatmark.new-conversation":setTasksView(false);void create();break;
      case "chatmark.new-folder":setFolderDialogOpen(true);break;
      case "chatmark.import":void importChat();break;
      case "chatmark.export":void exportChat();break;
      case "chatmark.settings":setSettingsOpen(true);break;
      case "chatmark.workspace.open":void openWorkspace("").catch(reportError);break;
      case "chatmark.workspace.manage":setWorkspaceDialogOpen(true);break;
      case "chatmark.workspace.reveal":void showWorkspace(settings!.workspace_root);break;
      case "chatmark.search":setSidebarOpen(true);window.requestAnimationFrame(()=>searchRef.current?.focus());break;
      case "chatmark.archive":void archive();break;
      case "chatmark.conversation.rename":setSidebarForm({operation:"rename-conversation",path:conversation!.id,value:conversation!.title});break;
      case "chatmark.conversation.tags":void openTagDialog();break;
      case "chatmark.conversation.move":setSidebarForm({operation:"move-conversation",path:conversation!.id,value:conversation!.folder});break;
      case "chatmark.conversation.pin":void toggleCurrentPinned();break;
      case "chatmark.conversation.encrypt":void toggleEncryption();break;
      case "chatmark.conversation.password":void changePassword();break;
      case "chatmark.conversation.decrypt":void removeEncryption();break;
      case "chatmark.conversation.trash":{const target=conversation||items.find(item=>item.id===lockedTarget?.id);if(target)setTrashTarget({kind:"conversation",path:target.id,name:target.title});break}
      case "chatmark.conversation.system":setSystemOpen(value=>!value);break;
      case "chatmark.task.schedule":void scheduleCurrent();break;
      case "chatmark.task.edit":setTaskDialog(menuTask!);break;
      case "chatmark.task.run":void menuTaskAction(()=>api.runTask(menuTask!.id));break;
      case "chatmark.task.stop":void menuTaskAction(()=>api.stopTask(menuTask!.id,menuTask!.last_run!.id));break;
      case "chatmark.task.toggle":void menuTaskAction(()=>api.enableTask(menuTask!.id,!menuTask!.enabled));break;
      case "chatmark.task.remove":if(window.confirm(t("Remove schedule “{value0}”? The conversation and its messages will be kept.",{value0:menuTask!.name})))void menuTaskAction(()=>api.deleteTask(menuTask!.id));break;
      case "chatmark.view.conversations":setSidebarOpen(true);setTasksView(false);setArchiveView(false);break;
      case "chatmark.view.archive":setSidebarOpen(true);setTasksView(false);setArchiveView(true);break;
      case "chatmark.view.tasks":setSidebarOpen(true);setTasksView(true);setArchiveView(false);break;
      case "chatmark.toggle-sidebar":setSidebarOpen(value=>!value);break;
      case "chatmark.toggle-context":setContextOpen(value=>!value);break;
      case "chatmark.theme.toggle":setColorModeOverride(previous=>(previous??configuredMode)==="dark"?"light":"dark");break;
      case "chatmark.theme.settings":setColorModeOverride(null);break;
      case "chatmark.help.shortcuts":setShortcutsOpen(true);break;
      case "chatmark.help.skills":void api.openSkillsFolder().catch(reportError);break;
      case "chatmark.help.instructions":void api.openWorkspaceInstructions().catch(reportError);break;
      case "chatmark.quit":void api.exit();break;
    }
  };
  const menuHandlerRef=useRef(menu);menuHandlerRef.current=menu;
  useEffect(()=>{const unlisten=events.menu(action=>menuHandlerRef.current(action));return()=>{void unlisten.then(fn=>fn())}},[]);
  useEffect(()=>{const close=events.closeRequested(async()=>{invalidateOperation();await api.lockAll();setRecoveryText(current=>current.filter(item=>!item.encrypted));setRecoveryTextOpen(false);setToolActivityByChat({});setConversation(null);setUndoSnapshot(null);setEditingMessage(null);await api.hide()});const exit=events.exitRequested(async()=>{invalidateOperation();await api.lockAll();await api.exit()});return()=>{void close.then(fn=>fn());void exit.then(fn=>fn())}},[]);
  useEffect(()=>{const lockOnSleep=()=>{if(document.visibilityState==="hidden"&&(conversation?.encrypted||hasEncryptedOperation||recoveryText.some(item=>item.encrypted))){invalidateOperation();void api.lockAll().finally(()=>{externalConsent.current.clear();setRecoveryText(current=>current.filter(item=>!item.encrypted));setRecoveryTextOpen(false);setToolActivityByChat({});setConversation(null);setUndoSnapshot(null);setEditingMessage(null);setComposer("");setPendingAttachments([]);setPendingImages([]);setActiveId("")})}};document.addEventListener("visibilitychange",lockOnSleep);return()=>document.removeEventListener("visibilitychange",lockOnSleep)},[conversation,hasEncryptedOperation,recoveryText]);
  useLayoutEffect(()=>{const messages=messagesRef.current;if(!messages||!conversation)return;const jump=pendingMessageJump.current;if(jump?.conversationId===conversation.id){pendingMessageJump.current=null;const target=Array.from(messages.querySelectorAll<HTMLElement>("[data-message-id]")).find(element=>element.dataset.messageId===jump.messageId);if(target){messages.scrollTop+=target.getBoundingClientRect().top-messages.getBoundingClientRect().top-16;return}setError(t("Referenced message is hidden or unavailable. Opened its conversation instead."))}messages.scrollTop=messages.scrollHeight},[conversation?.id,messageJumpRevision]);
  useLayoutEffect(()=>{
    const container=messagesRef.current;
    if(container&&(generatingId||compacting))scrollStreamingContentIntoView(container,compacting);
  },[streamText,streamReasoning,generatingId,compacting,conversation?.id,operationFor(activeId)?.status,toolActivityByChat[activeId]]);

  const parents=useMemo(()=>new Map(items.map(item=>[item.id,item])),[items]);
  const openMarkdownConversation=async(target:ConversationLink)=>{
    if(!settings?.workspace_root||busy)throw new Error("Wait for the current conversation operation to finish before opening this link.");
    const workspace=workspaceVersion.current;const selection=loadSequence.current;const request=++markdownLinkSequence.current;
    const current=()=>workspace===workspaceVersion.current&&selection===loadSequence.current&&request===markdownLinkSequence.current;
    let meta:ConversationMeta|undefined;
    try{
      if("path" in target)meta=await api.resolveConversationPath(settings.workspace_root,target.path);
      else{meta=parents.get(target.id);if(!meta)meta=(await api.list()).find(item=>item.id===target.id)}
    }catch(error){if(current())throw error;return;}
    if(!current())return;
    if(!meta)throw new Error("Referenced conversation is unavailable in this workspace.");
    const resolved=meta;
    setItems(current=>current.some(item=>item.id===resolved.id)?current.map(item=>item.id===resolved.id?resolved:item):[...current,resolved]);
    setSettingsOpen(false);setSettingsPreview(null);setTasksView(false);setSearch("");setArchiveView(meta.archived);setSelectedFolder(meta.folder);
    await select(meta.id,target.messageId,meta);
  };
  const openParent=(parent:ConversationMeta,messageId:string|null)=>{setSearch("");setArchiveView(parent.archived);setSelectedFolder(parent.folder);void select(parent.id,messageId)};
  const filtered=useMemo(()=>[...(tagSearch===null?searchMatches||items:items.filter(item=>tagSearch.length>0&&tagSearch.every(selected=>item.tags.some(tag=>tagKey(tag)===tagKey(selected))))).filter(item=>item.archived===archiveView)].sort((a,b)=>(archiveView?0:Number(b.pinned)-Number(a.pinned))||(sortMode==="title"?a.title.localeCompare(b.title):sortMode==="created"?b.created_at.localeCompare(a.created_at):b.updated_at.localeCompare(a.updated_at))),[items,searchMatches,archiveView,sortMode,search]);
  const pinnedItems=useMemo(()=>archiveView?[]:filtered.filter(item=>item.pinned),[filtered,archiveView]);
  const regularItems=useMemo(()=>archiveView?filtered:filtered.filter(item=>!item.pinned),[filtered,archiveView]);
  const tree=useMemo(()=>archiveView?regularItems.map(item=>({...item,children:[]})):buildConversationTree(regularItems.filter(item=>!item.folder),sortMode),[regularItems,archiveView,sortMode]);
  const folderTree=useMemo(()=>{
    if(!search.trim())return buildFolderTree(folders);
    const matchingPaths=new Set<string>();
    for(const item of regularItems){
      if(!item.folder)continue;
      const parts=item.folder.split("/");
      for(let depth=1;depth<=parts.length;depth++)matchingPaths.add(parts.slice(0,depth).join("/"));
    }
    return buildFolderTree(folders.filter(folder=>matchingPaths.has(folder.path)));
  },[folders,regularItems,search]);
  const operationForVisible=operationFor(activeId);
  const messages=conversation?visibleMessages(conversation).filter(message=>!(operationForVisible?.kind==="reply"&&operationForVisible.initialMessageIds&&message.role==="assistant"&&!operationForVisible.initialMessageIds.includes(message.id))).map(message=>operationForVisible?.continuationMessageId===message.id?{...message,content:(operationForVisible.continuationContent||"")+streamText,reasoning:(operationForVisible.continuationReasoning||"")+streamReasoning}:message):[];
  const unlockedId=conversation?.encrypted?conversation.id:null;
  const lastConversationalMessage=[...messages].reverse().find(message=>message.role==="user"||message.role==="assistant");
  const canContinue=!!conversation?.default_provider&&!!conversation?.default_model&&!!lastConversationalMessage;
  const provider=settings?.providers.find(item=>item.id===conversation?.default_provider);
  const thinkingKey=provider&&conversation?.default_model?JSON.stringify([provider.id,provider.kind,provider.base_url,provider.headers,provider.has_api_key,conversation.default_model,settings?.workspace_root,settingsRevision]):null;
  useEffect(()=>{
    let cancelled=false;
    setThinkingOptions(null);
    if(!thinkingKey||!provider?.id||!conversation?.default_model)return;
    const providerId=provider.id, model=conversation.default_model;
    const apply=(value:ThinkingOptions)=>{
      if(cancelled)return;
      setThinkingOptions({key:thinkingKey,value});
      if(value.status!=="unavailable"){
        const preferred=preferredThinkingMode(providerId,model);
        if(preferred&&!value.modes.includes(preferred))rememberThinkingMode(providerId,model,"auto");
      }
      if(value.status!=="unavailable")setConversation(current=>current?.default_provider===providerId&&current.default_model===model&&!value.modes.includes(current.thinking_mode)?{...current,thinking_mode:"auto"}:current);
    };
    void api.modelThinkingOptions(providerId,model).then(apply).catch(()=>apply({modes:["auto"],status:"unavailable"}));
    return()=>{cancelled=true};
  },[thinkingKey]);
  const currentThinkingOptions=thinkingOptions?.key===thinkingKey?thinkingOptions:null;
  const thinkingModes=currentThinkingOptions?.value.modes||["auto"];
  const thinkingReady=!thinkingKey||!!currentThinkingOptions;
  const thinkingCanGenerate=thinkingReady&&(!currentThinkingOptions||!conversation||thinkingModes.includes(conversation.thinking_mode));
  const compactThinkingReady=compactProviderId!==conversation?.default_provider||compactModel!==conversation?.default_model||thinkingCanGenerate;
  const visibleSettings=settingsPreview||settings;
  const configuredMode=resolvedMode(visibleSettings?.color_mode||"system",systemDark);
  const colorMode=settingsPreview?configuredMode:colorModeOverride||configuredMode;
  const appStyle=visibleSettings?appearanceVariables({...visibleSettings,color_mode:colorMode},systemDark):undefined;
  const shellStyle={...appStyle,"--sidebar-width":`${sidebarWidth}px`} as React.CSSProperties;
  const clampSidebarWidth=(width:number)=>Math.min(Math.max(width,240),Math.min(640,Math.max(240,window.innerWidth-360)));
  const selectedOperation=operationFor(activeId);
  const liveTokensPerSecond=streamStartedAt!==null&&streamCharacters>0?Math.ceil(streamCharacters/4)/Math.max((performance.now()-streamStartedAt)/1000,.001):null;
  const streamingMessage:Message={id:compacting?"compact-stream":"stream",role:compacting?"summary":"assistant",content:streamText||(!streamReasoning?"…":""),reasoning:streamReasoning,created_at:new Date().toISOString(),attachments:[],state:"active",interrupted:false,source_message_ids:[],provider:compacting?selectedOperation?.providerId:null,model:compacting?selectedOperation?.model:null,tokens_per_second:liveTokensPerSecond,output_tokens:Math.ceil(streamCharacters/4)};
  const menuConversation=sidebarMenu?.kind==="conversation"?items.find(item=>item.id===sidebarMenu.path):undefined;
  const menuFolder=sidebarMenu?.kind==="folder"?folders.find(folder=>folder.path===sidebarMenu.path):undefined;

  const recordedConversationCost=useMemo(()=>conversation?.messages.reduce<number|null>((total,message)=>{
    const cost=message.cost;
    return cost!=null&&Number.isFinite(cost)&&cost>=0?(total??0)+cost:total;
  },null)??null,[conversation?.messages]);
  const themeToggle = <button className="icon theme-toggle" type="button" title={colorMode==="dark" ? t("Day mode") : t("Night mode")} aria-label={colorMode==="dark" ? t("Switch to day mode") : t("Switch to night mode")} onClick={()=>menu("chatmark.theme.toggle")}>{colorMode==="dark" ? <Sun size={17}/> : <Moon size={17}/>}</button>;
  const selectedTaskView=tasksView?tasks.find(task=>task.id===selectedTaskId):undefined;
  return <I18nProvider language={language}><MarkdownNavigationProvider open={openMarkdownConversation} onError={reportError}><ArticleResultsProvider items={items} workspaceRoot={settings?.workspace_root||""}><main className={`shell ${sidebarOpen?"":"sidebar-collapsed"}${workspaceUnavailable?" workspace-unavailable-shell":""}`} style={shellStyle} onClick={()=>sidebarMenu&&setSidebarMenu(null)}>
    {workspaceUnavailable ? <WorkspaceRecovery path={settings?.workspace_root||""} busy={busy} items={recoveryText} retry={()=>void switchWorkspace(settings?.workspace_root||"")} open={()=>void openWorkspace("").catch(e=>setError(errorMessage(e)))} manage={()=>setWorkspaceDialogOpen(true)} settings={()=>setSettingsOpen(true)} forget={()=>void forgetWorkspace(settings?.workspace_root||"")}/> : <>
    {sidebarOpen && <Sidebar
      settings={settings} selectedFolder={selectedFolder} search={search} searchRef={searchRef}
      selectedTags={selectedTags} archiveView={archiveView} sortMode={sortMode} pinnedItems={pinnedItems}
      tasksView={tasksView} onTasksChange={setTasksView}
      taskList={<TaskList tasks={tasks} activeId={selectedTaskId||""} onSelect={setSelectedTaskId} onEdit={setTaskDialog} onChange={()=>refreshTasks()} onError={reportError}/>}
      regularItems={regularItems} tree={tree} folderTree={folderTree} activeId={activeId} runningIds={allRunningIds} unlockedId={unlockedId}
      parents={parents} allTags={allTags} onSettings={() => setSettingsOpen(true)}
      onNewFolder={() => setFolderDialogOpen(true)} onNewConversation={() => void create()}
      onSearchChange={setSearch}
      onArchiveChange={setArchiveView} onSortChange={setSortMode} onSelectFolder={setSelectedFolder}
      onSelect={id => void select(id)} onConversationMenu={showConversationMenu} onFolderMenu={showFolderMenu}
      onRootMenu={showRootMenu} onOpenParent={openParent}
      onDropConversation={(id, folder) => void moveByDrop(id, folder)} onDropFolder={(path, parent) => void moveFolderByDrop(path, parent)}
      onManageTags={() => setTagsOpen(true)} onTagSelect={tag => setSearch(current => {const available=new Map(allTags.map(item=>[tagKey(item.name),item.name]));const active=(tagSearchValues(current)||[]).map(value=>available.get(tagKey(value))).filter((value):value is string=>!!value);const next=active.some(value=>tagKey(value)===tagKey(tag))?active.filter(value=>tagKey(value)!==tagKey(tag)):[...active,tag];return next.length?`tag:${next.join(", ")}`:""})}
      onSwitchWorkspace={path => void switchWorkspace(path)} onManageWorkspaces={() => setWorkspaceDialogOpen(true)}
      onImportConversation={() => void importChat()}
    />}
    {sidebarOpen && <div className="sidebar-resizer" role="separator" aria-label={t("Resize sidebar")} aria-orientation="vertical" tabIndex={0} onPointerDown={event=>event.currentTarget.setPointerCapture(event.pointerId)} onPointerMove={event=>{if(event.currentTarget.hasPointerCapture(event.pointerId))setSidebarWidth(clampSidebarWidth(event.clientX))}} onPointerUp={event=>{if(event.currentTarget.hasPointerCapture(event.pointerId))event.currentTarget.releasePointerCapture(event.pointerId)}} onKeyDown={event=>{if(event.key==="ArrowLeft")setSidebarWidth(width=>clampSidebarWidth(width-20));if(event.key==="ArrowRight")setSidebarWidth(width=>clampSidebarWidth(width+20))}}/>}
    <section className={`content ${selectedTaskView?"show-task-details":""}`}>
    {selectedTaskView && <TaskDetails key={`${settings?.workspace_root}:${selectedTaskView.id}`} task={selectedTaskView} onEdit={setTaskDialog} onOpenConversation={id=>{setTasksView(false);void select(id)}} onChange={()=>refreshTasks()} sidebarToggle={<button className="icon header-icon-button" aria-label={sidebarOpen ? t("Hide sidebar") : t("Show sidebar")} onClick={()=>setSidebarOpen(value=>!value)}>{sidebarOpen?<PanelLeftClose/>:<PanelLeftOpen/>}</button>}/>}
    <header className="topbar"><button className="icon header-icon-button sidebar-toggle" title={sidebarOpen ? t("Hide sidebar") : t("Show sidebar")} aria-label={sidebarOpen ? t("Hide sidebar") : t("Show sidebar")} aria-expanded={sidebarOpen} onClick={()=>setSidebarOpen(value=>!value)}>{sidebarOpen ? <PanelLeftClose size={18}/> : <PanelLeftOpen size={18}/>}</button>{conversation ? <>
      <div className={`topbar-title-group ${conversation.tags.length ? "has-tags" : ""}`}>
        <div className="topbar-title-field">
          {conversation.archived?<strong className="title-input" title={conversation.title}>{conversation.title}</strong>:<input className="title-input" value={conversation.title} disabled={allRunningIds.has(conversation.id)} onChange={e=>{taskDirty.current=true;setConversation({...conversation,title:e.target.value})}} onBlur={()=>taskDirty.current&&!allRunningIds.has(conversation.id)&&void persist(conversation)}/>}
          {conversation.tags.length>0&&<span className="topbar-title-measure" aria-hidden="true">{conversation.title || " "}</span>}
        </div>
        {conversation.tags.length>0&&<div className="topbar-tags" aria-label={t("Conversation tags")}>{conversation.tags.map(tag=><span className="topbar-tag" key={tagKey(tag)} title={tag}>{tag}</span>)}</div>}
      </div>
      {conversation.archived?<div className="top-actions"><button className="icon" title={t("Restore conversation")} aria-label={t("Restore conversation")} onClick={archive}><ArchiveRestore/></button><button className="icon" title={t("Move to Trash")} aria-label={t("Move to Trash")} onClick={()=>setTrashTarget({kind:"conversation",path:conversation.id,name:conversation.title})}><Trash2/></button></div>:<div className="top-actions"><button className="icon" title={t("Rename conversation")} aria-label={t("Rename conversation")} onClick={()=>setSidebarForm({operation:"rename-conversation",path:conversation.id,value:conversation.title})}><Pencil/></button><button className="icon" title={t("Edit Tags")} aria-label={t("Edit Tags")} onClick={()=>void openTagDialog()}><Tag/></button><ConversationToolbox pinned={conversation.pinned} encrypted={conversation.encrypted} hasHidden={conversation.messages.some(message=>message.state==="deleted"||message.state==="excluded")} createdAt={conversation.created_at} updatedAt={conversation.updated_at} onSchedule={()=>void scheduleCurrent()} onMove={()=>setSidebarForm({operation:"move-conversation",path:conversation.id,value:conversation.folder})} onPin={()=>void toggleCurrentPinned()} onArchive={()=>void archive()} onToggleEncryption={()=>void toggleEncryption()} onExport={()=>void exportChat()} onRestoreHidden={restoreHidden} onChangePassword={()=>void changePassword()} onRemoveEncryption={()=>void removeEncryption()} onTrash={()=>setTrashTarget({kind:"conversation",path:conversation.id,name:conversation.title})}/><button onClick={()=>setContextOpen(value=>!value)}><FileText/>{t("Context")}{" "}<span>{estimatedTokens(conversation).toLocaleString(locale)}{" "}{t("est.")}</span></button></div>}
    </> : <><strong>{lockedTarget?.title || t("Chatmark")}</strong>{themeToggle}</>}</header>
    {conversation ? <div className="conversation-layout"><ConversationView
      conversation={conversation} messages={messages} messagesRef={messagesRef} systemOpen={systemOpen} documentActions={<div className="conversation-document-actions"><GenerationCost cost={recordedConversationCost} label="Recorded conversation cost (USD)"/>{themeToggle}</div>}
      compacting={compacting} compactSelection={visibleCompactSelection} streamingMessage={streamingMessage} toolActivity={toolActivityByChat[conversation.id]||[]} streamingToolMessageId={selectedOperation?.toolMessageId} activeToolMessageId={selectedOperation?.toolMessageId}
      generating={!!generatingId&&!selectedOperation?.continuationMessageId} generationStatus={selectedOperation?.status} editingMessage={editingMessage} busy={busy||scheduledBusy||runningIds.has(activeId)}
      onParentClick={() => { const parent = parents.get(conversation.parent_conversation_id!); if (parent) openParent(parent, conversation.forked_from_message_id ?? null); else setError(t("Parent conversation is unavailable.")); }}
      onToggleSystem={() => setSystemOpen(value => !value)}
      onSystemChange={system_prompt => {taskDirty.current=true;setConversation({ ...conversation, system_prompt })}}
      onSystemSave={() => {if(taskDirty.current)void persist(conversation)}}
      onEditingChange={(id, content) => setEditingMessage(current => current?.id === id ? { ...current, content } : current)}
      onEditingSave={() => void saveEditedMessage()} onEditingCancel={() => setEditingMessage(null)}
      onSelectCompact={selectForCompact}
      onRestoreCompact={id => { void (async () => { try { const updated = await api.restoreCompact(conversation.id, id); setConversation(updated); await refresh(updated.id); } catch (error) { setError(errorMessage(error)); } })(); }}
      onContinue={message => void continueResponse(message)} onRegenerate={message => void regenerate(message)}
      onEdit={editMessage} onDelete={deleteMessage} onFork={id => void forkAt(id)}
      onOpenLinkError={reportError}
      onOpenReference={(id,messageId)=>{const target=parents.get(id);if(!target){setError(t("Referenced conversation is unavailable."));return}openParent(target,messageId)}}
    >
      {!conversation.archived && <Composer
        conversation={conversation} settings={settings} text={composer} pendingAttachments={pendingAttachments} pendingImages={pendingImages}
        compactCount={visibleCompactSelection.length} compactEstimatedTokens={compactEstimatedTokens} compactProviderId={compactProviderId}
        compactModel={compactModel} compactProviderLocal={compactProvider?.local} providerLocal={provider?.local}
        compacting={compacting} compactThinkingReady={compactThinkingReady} busy={busy||scheduledBusy||runningIds.has(activeId)} generating={!!generatingId}
        modelPinning={modelPinning} thinkingModes={thinkingModes} thinkingReady={thinkingReady}
        thinkingUnavailableReason={!thinkingReady ? "Checking model capabilities…" : currentThinkingOptions?.value.status === "unavailable" ? "Could not check model capabilities. Your choice is preserved; select Auto to generate now." : currentThinkingOptions?.value.status === "unknown" ? "Model capabilities are unknown; using provider default" : thinkingModes.length === 1 ? "This model does not expose thinking controls" : undefined}
        thinkingCanGenerate={thinkingCanGenerate} canContinue={canContinue} pendingResponse={lastConversationalMessage?.role === "user"}
        sendAction={sendAction} onTextChange={setComposer} onPaste={pasteImage}
        skills={skills} permanentSkills={conversation.context.skill_ids||[]} nextSkills={nextSkillIds} referenceItems={items}
        toolsEnabled={toolsEnabled}
        onToolsChange={enabled=>{setToolsEnabled(enabled);if(settings?.workspace_root){writeChatToolsEnabled(settings.workspace_root,conversation.id,enabled);writeChatWebToolsEnabled(settings.workspace_root,conversation.id,enabled)}}}
        onAddSkill={id=>setNextSkillIds(current=>current.includes(id)||conversation.context.skill_ids?.includes(id)?current:[...current,id])}
        onRemoveSkill={id=>{setNextSkillIds(current=>current.filter(value=>value!==id));if(conversation.context.skill_ids?.includes(id))void changePermanentSkill(id,true)}}
        onToggleSkill={id=>void changePermanentSkill(id)}
        onRemoveAttachment={id => setPendingAttachments(items => items.filter(item => item.id !== id))}
        onRemoveImage={id => setPendingImages(items => items.filter(item => item.id !== id))}
        onAttach={() => void attach()} onAddReference={addReference} onOpenModels={() => void refreshModels()}
        onCompactModelSelect={(providerId, model) => setCompactModelChoice({ conversationId: conversation.id, workspace: workspaceVersion.current, providerId, model })}
        onModelSelect={(default_provider, default_model) => {taskDirty.current=true;setConversation(current => current?.id === conversation.id ? { ...current, default_provider, default_model, thinking_mode: preferredThinkingMode(default_provider, default_model) || "auto" } : current)}}
        onPinModel={(providerId, model, pinned) => void pinModel(providerId, model, pinned)}
        onThinkingChange={thinking_mode => { taskDirty.current=true;rememberThinkingMode(conversation.default_provider, conversation.default_model, thinking_mode); setConversation(current => current?.id === conversation.id ? { ...current, thinking_mode } : current); }}
        onCancelCompact={() => { setCompactSelection([]); setCompactModelChoice(null); }} onCompact={() => void compact()}
        onSendActionChange={setSendAction} onSend={activateSendAction} onStop={() => void stop()}
      />}
    </ConversationView>{!conversation.archived&&contextOpen&&<ContextPanel conversation={conversation} provider={provider} skills={skills} generationActive={!!generatingId} close={()=>setContextOpen(false)} toggleMessage={toggleContextMessage} persist={next=>void persist(next)}/>}</div> : lockedTarget ? <div className="no-selection locked-conversation"><LockKeyhole/><h1>{t("Conversation is locked")}</h1><p>{t("Enter the password to view its messages.")}</p><button className="primary" onClick={()=>setUnlockTarget(lockedTarget)}><UnlockKeyhole/>{t("Unlock conversation")}</button></div> : <div className="no-selection"><MessageSquarePlus/><h1>{t("No conversation selected")}</h1><button className="primary" onClick={create}>{t("Create conversation")}</button></div>}</section>
    </>}
    {!workspaceUnavailable&&!!recoveryText.length&&<div className="toast notice-toast"><span>{t("Unsaved text from an unavailable workspace")}</span><button onClick={()=>setRecoveryTextOpen(true)}>{t("Review")}</button><button className="icon" aria-label={t("Dismiss")} onClick={()=>setRecoveryText([])}><X/></button></div>}
    {recoveryTextOpen&&<Modal title={t("Unsaved text")} close={()=>setRecoveryTextOpen(false)}><div className="settings-body"><WorkspaceText items={recoveryText}/></div></Modal>}
    {taskNotice&&!workspaceUnavailable&&!error && <div className={`toast notice-toast task-notice ${taskNotice.failed?"task-notice-failed":""}`} role={taskNotice.failed?"alert":"status"}><span>{taskNotice.name}: {taskNotice.failed ? t("run failed") : t("new result")}</span><button onClick={()=>{setSelectedTaskId(taskNotice.id);setTasksView(true);setTaskNotice(null)}}>{t("Open task")}</button><button className="icon" aria-label={t("Dismiss task notification")} onClick={()=>setTaskNotice(null)}><X/></button></div>}
    {exportNotice&&!error&&!taskNotice&&!undoSnapshot && <div className="toast notice-toast" role="status"><span>{exportNotice.message}</span><button className="icon" aria-label={t("Dismiss export notification")} onClick={()=>setExportNotice(null)}><X/></button></div>}
    {error && <ErrorToast key={error} message={error} dismiss={()=>setError("")}/>}
    {undoSnapshot&&conversation&&undoSnapshot.id===conversation.id&&undoSnapshot.encrypted===conversation.encrypted&&!error && <div className="toast notice-toast undo-toast" role="status"><span>{t("Conversation updated")}</span><button onClick={()=>void undoLastChange()}>{t("Undo")}</button><button className="icon" aria-label={t("Dismiss")} onClick={()=>setUndoSnapshot(null)}><X/></button></div>}
    {encryptDialogOpen && <ConversationPasswordDialog mode="encrypt" submit={encryptConversation} close={()=>setEncryptDialogOpen(false)}/>}
    {unlockTarget && <ConversationPasswordDialog mode="unlock" submit={unlockConversation} close={()=>setUnlockTarget(null)}/>}
    {pendingBranch && <EncryptedBranchDialog submit={(encrypted,password)=>createBranch(pendingBranch,encrypted,password)} close={()=>setPendingBranch(null)}/>}
    {sidebarMenu && <div className="context-menu" style={{left:sidebarMenu.x,top:sidebarMenu.y}} onClick={event=>event.stopPropagation()}>{sidebarMenu.kind!=="conversation"&&<><button onClick={()=>{const folder=sidebarMenu.path;setSidebarMenu(null);void createAtFolder(folder)}}><MessageSquarePlus/>{t("New conversation")}</button><button onClick={()=>{setSelectedFolder(sidebarMenu.path);setSidebarMenu(null);setFolderDialogOpen(true)}}><FolderPlus/>{t("New folder")}</button></>}{menuConversation&&<>{!menuConversation.archived&&<><button onClick={()=>{setSidebarForm({operation:"rename-conversation",path:menuConversation.id,value:menuConversation.title});setSidebarMenu(null)}}><Pencil/>{t("Rename")}</button><button onClick={()=>{setSidebarForm({operation:"move-conversation",path:menuConversation.id,value:menuConversation.folder});setSidebarMenu(null)}}><FolderOpen/>{t("Move to Folder")}</button><button onClick={()=>{setSidebarMenu(null);void openTagDialog(menuConversation.id)}}><Tag/>{t("Edit Tags")}</button><button onClick={()=>void togglePinnedFromMenu(menuConversation.id)}><Pin/>{menuConversation.pinned ? t("Unpin") : t("Pin")}</button><div className="context-separator"/></>}<button onClick={()=>void archiveFromMenu(menuConversation.id)}>{menuConversation.archived?<ArchiveRestore/>:<Archive/>}{menuConversation.archived ? t("Restore") : t("Archive")}</button><div className="context-separator"/><button className="danger" onClick={()=>{setTrashTarget({kind:"conversation",path:menuConversation.id,name:menuConversation.title});setSidebarMenu(null)}}><Trash2/>{t("Move to Trash…")}</button></>}{menuFolder&&<><div className="context-separator"/><button onClick={()=>{setSidebarForm({operation:"rename-folder",path:menuFolder.path,value:menuFolder.name});setSidebarMenu(null)}}><Pencil/>{t("Rename folder")}</button><button className="danger" onClick={()=>{setTrashTarget({kind:"folder",path:menuFolder.path,name:menuFolder.name});setSidebarMenu(null)}}><Trash2/>{t("Move to Trash")}</button></>}</div>}
    {folderDialogOpen && <NewFolderDialog parent={selectedFolder} busy={folderBusy} submit={name=>void createFolder(name)} close={()=>!folderBusy&&setFolderDialogOpen(false)}/>}
    {taskDialog && <TaskDialog key={taskDialog.id} initial={taskDialog} settings={settings} conversations={items} skills={skills} onClose={()=>setTaskDialog(null)} onSaved={()=>{setSelectedTaskId(taskDialog.id);setTaskDialog(null);setTasksView(true);refreshTasks()}}/>}
    {sidebarForm && <SidebarFormDialog state={sidebarForm} folders={folders} busy={busy} submit={value=>void submitSidebarForm(value)} close={()=>!busy&&setSidebarForm(null)}/>}
    {trashTarget && <Modal title={draftIdRef.current===trashTarget.path ? t("Discard “{value0}”?",{value0:trashTarget.name}) : t("Move “{value0}” to Trash?",{value0:trashTarget.name})} close={()=>!busy&&setTrashTarget(null)}><div className="settings-body"><p>{draftIdRef.current===trashTarget.path ? t("This unsaved conversation will be discarded.") : trashTarget.kind==="folder" ? t("The folder and all active conversations inside it will be moved to the system Trash.") : t("The conversation and its attachments will be moved to the system Trash.")}</p></div><footer className="modal-footer"><button onClick={()=>setTrashTarget(null)} disabled={busy}>{t("Cancel")}</button><button className="danger-button" onClick={()=>void confirmTrash()} disabled={busy}>{busy ? t("Moving…") : draftIdRef.current===trashTarget.path ? t("Discard") : t("Move to Trash")}</button></footer></Modal>}
    {tagsOpen && <Modal title={t("Manage tags")} close={()=>!busy&&setTagsOpen(false)}><div className="settings-body"><p>{t("Tags are stored with conversations in this workspace. Deleting a tag removes it from every conversation, including archived and encrypted ones.")}</p><div className="tag-manager-list">{allTags.map(item=><div className="tag-manager-row" key={tagKey(item.name)}><Tag/><span>{item.name}</span><small>{item.count} {item.count===1 ? t("conversation") : t("conversations")}</small><button className="danger-link" disabled={busy} onClick={()=>void deleteTag(item.name)}><Trash2/>{t("Delete")}</button></div>)}{!allTags.length&&<p>{t("No tags yet. Open a conversation to add one.")}</p>}</div></div><footer className="modal-footer"><button onClick={()=>{setTagsOpen(false);openTagDialog()}} disabled={!conversation||conversation.archived}>{t("Add to current conversation")}</button><button onClick={()=>setTagsOpen(false)}>{t("Done")}</button></footer></Modal>}
    {tagsDialogOpen&&tagsDialogTarget && <Modal title={t("Tags")} close={()=>!busy&&setTagsDialogOpen(false)}><div className="settings-body"><section><TagEditor tags={detailTags} catalog={allTags.map(item=>item.name)} onChange={setDetailTags}/></section></div><footer className="modal-footer"><button onClick={()=>setTagsDialogOpen(false)} disabled={busy}>{t("Cancel")}</button><button className="primary" disabled={busy} onClick={async()=>{if(!chatIsEditable(tagsDialogTarget.id))return;if(tagsDialogTarget.id===conversation?.id){if(await persist({...conversation,tags:detailTags}))setTagsDialogOpen(false)}else{setBusy(true);try{await api.save({...tagsDialogTarget,tags:detailTags});await refresh(activeId);setTagsDialogOpen(false)}catch(e){setError(errorMessage(e))}finally{setBusy(false)}}}}>{t("Save")}</button></footer></Modal>}
    {workspaceDialogOpen&&settings && <WorkspaceDialog settings={settings} busy={busy} create={createWorkspace} openWorkspace={openWorkspace} forget={forgetWorkspace} show={showWorkspace} close={()=>setWorkspaceDialogOpen(false)}/>}
    {shortcutsOpen && <KeyboardShortcutsDialog keybindings={settings?.keybindings} onClose={()=>setShortcutsOpen(false)}/>}
    {settingsOpen&&settings && <SettingsDialog value={settings} availableModels={availableModels} conversations={items} onOpenMemorySource={(id,messageId)=>{const target=parents.get(id);if(!target){setError(t("Source conversation is unavailable."));return}setSettingsOpen(false);setSettingsPreview(null);setTasksView(false);openParent(target,messageId)}} onSkillsChanged={()=>setSkillsRevision(value=>value+1)} manageWorkspaces={()=>{setSettingsOpen(false);setSettingsPreview(null);setWorkspaceDialogOpen(true)}} preview={input=>setSettingsPreview({...settings,...input,providers:settings.providers})} close={()=>{setSettingsPreview(null);setSettingsOpen(false)}} save={async input=>{
      try{
        const previousRoot=settings.workspace_root;if(input.workspace_root!==previousRoot){workspaceVersion.current++;loadSequence.current++;listSequence.current++;activeIdRef.current=""}const next=await api.saveSettings(input);setSettings(next);setSettingsRevision(value=>value+1);setSettingsPreview(null);setColorModeOverride(null);setSettingsOpen(false);
        if(next.workspace_root!==previousRoot){setConversation(null);setActiveId("");setSelectedFolder("");setArchiveView(false);localStorage.removeItem("chatmark-active-conversation")}
        if(next.workspace_root&&await api.workspaceStatus(next.workspace_root))await refresh();
      }catch(e){setError(errorMessage(e))}
    }}/>}
  </main></ArticleResultsProvider></MarkdownNavigationProvider></I18nProvider>;
}
