import type { ClipboardEvent } from "react";
import { Check, CircleAlert, FileText, Globe2, LoaderCircle, Paperclip, Search, Sparkles, Square, Wrench, X } from "lucide-react";
import { ModelPicker } from "./ModelPicker";
import { ThinkingPicker } from "./ThinkingPicker";
import { SendActions, type SendAction } from "./SendActions";
import { SkillChips, SkillPicker } from "./SkillPicker";
import type { Skill, ToolActivity } from "./api";
import type { AppSettings, Attachment, Conversation } from "./model";
import "./tool-activity.css";

export type PendingImage = { id: string; name: string; mimeType: string; data: string };

type ComposerProps = {
  conversation: Conversation;
  settings: AppSettings | null;
  text: string;
  pendingAttachments: Attachment[];
  pendingImages: PendingImage[];
  compactCount: number;
  compactEstimatedTokens: number;
  compactProviderId: string | null;
  compactModel: string | null | undefined;
  compactProviderLocal: boolean | undefined;
  providerLocal: boolean | undefined;
  compacting: boolean;
  compactThinkingReady: boolean;
  busy: boolean;
  generating: boolean;
  modelPinning: boolean;
  thinkingModes: string[];
  thinkingReady: boolean;
  thinkingUnavailableReason?: string;
  thinkingCanGenerate: boolean;
  canContinue: boolean;
  pendingResponse: boolean;
  sendAction: SendAction;
  skills: Skill[];
  permanentSkills: string[];
  nextSkills: string[];
  toolsEnabled: boolean;
  webToolsEnabled: boolean;
  toolActivity: ToolActivity[];
  onToolsChange: (enabled:boolean)=>void;
  onWebToolsChange: (enabled:boolean)=>void;
  onAddSkill: (id:string)=>void;
  onRemoveSkill: (id:string)=>void;
  onToggleSkill: (id:string)=>void;
  onTextChange: (value: string) => void;
  onPaste: (event: ClipboardEvent<HTMLTextAreaElement>) => void;
  onRemoveAttachment: (id: string) => void;
  onRemoveImage: (id: string) => void;
  onAttach: () => void;
  onAddReference: () => void;
  onOpenModels: () => void;
  onCompactModelSelect: (providerId: string, model: string) => void;
  onModelSelect: (providerId: string, model: string) => void;
  onPinModel: (providerId: string, model: string, pinned: boolean) => void;
  onThinkingChange: (mode: string) => void;
  onCancelCompact: () => void;
  onCompact: () => void;
  onSendActionChange: (action: SendAction) => void;
  onSend: () => void;
  onStop: () => void;
};

export function Composer({
  conversation, settings, text, pendingAttachments, pendingImages, compactCount, compactEstimatedTokens,
  compactProviderId, compactModel, compactProviderLocal, providerLocal, compacting, compactThinkingReady,
  busy, generating, modelPinning, thinkingModes, thinkingReady, thinkingUnavailableReason,
  thinkingCanGenerate, canContinue, pendingResponse, sendAction, onTextChange, onPaste,
  onRemoveAttachment, onRemoveImage, onAttach, onAddReference, onOpenModels, onCompactModelSelect,
  onModelSelect, onPinModel, onThinkingChange, onCancelCompact, onCompact, onSendActionChange,
  onSend, onStop, skills, permanentSkills, nextSkills, onAddSkill, onRemoveSkill, onToggleSkill,
  toolsEnabled, webToolsEnabled, toolActivity, onToolsChange, onWebToolsChange,
}: ComposerProps) {
  return <div className={`composer-wrap ${compactCount ? "composer-wrap-compact" : ""}`}>
    {!compactCount && toolActivity.length > 0 && <div className="tool-activity-panel" aria-label="Tool activity" aria-live="polite">
      <span className="tool-activity-heading">Tool activity</span>
      <div className="tool-activity-list">{toolActivity.map(item => <div className="tool-activity-row" key={item.call_id} title={`${item.name}: ${item.target} (${item.status})`}>
        {item.name === "web_search" || item.name === "read_web_page" ? <Globe2/> : item.name === "search_files" ? <Search/> : <FileText/>}
        <span className="tool-activity-name">{item.name.replaceAll("_", " ")}</span>
        <span className="tool-activity-target" title={item.target}>{item.target}</span>
        {item.status === "started" ? <LoaderCircle className="tool-activity-spinner" aria-label="Running"/> : item.status === "failed" ? <CircleAlert aria-label="Failed"/> : item.status === "stopped" ? <X aria-label="Stopped"/> : <Check aria-label="Completed"/>}
      </div>)}</div>
    </div>}
    <div className="composer">
      {compactCount ? <div className="composer-compact-summary" aria-live="polite"><strong>Compact</strong><span>{compactCount === 1 ? "Choose the other end of the range" : `${compactCount} messages · ~${compactEstimatedTokens.toLocaleString()} tokens`}</span></div> : <>
        <SkillChips skills={skills} permanent={permanentSkills} once={nextSkills} onRemove={onRemoveSkill} onToggle={onToggleSkill}/>
        {(!!pendingAttachments.length || !!pendingImages.length) && <div className="pending-attachments">
          {pendingAttachments.map(item => <span className="chip" key={item.id}>{item.kind}: {item.name}<button onClick={() => onRemoveAttachment(item.id)}><X/></button></span>)}
          {pendingImages.map(image => <span className="chip" key={image.id}><img className="pending-image-preview" src={`data:${image.mimeType};base64,${image.data}`} alt=""/>{image.name}<button aria-label={`Remove ${image.name}`} onClick={() => onRemoveImage(image.id)}><X/></button></span>)}
        </div>}
        <textarea autoFocus value={text} onChange={event => onTextChange(event.target.value)} onPaste={onPaste} onKeyDown={event => { if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) { event.preventDefault(); onSend(); } }} placeholder="Message the model…" disabled={generating||busy}/>
      </>}
      <div className="composer-toolbar"><div>
        {compactCount ? <ModelPicker providers={settings?.providers || []} providerId={compactProviderId} model={compactModel} defaultProviderId={settings?.default_provider} defaultModel={settings?.default_model} ariaLabel="Compact model" disabled={compacting} onOpen={onOpenModels} onSelect={onCompactModelSelect}/> : <>
          <button className="attach-button" title="Attach a copy" disabled={busy} onClick={onAttach}><Paperclip/></button>
          <button className="attach-button" title="Add reference" aria-label="Add reference" disabled={busy} onClick={onAddReference}>＋</button>
          <SkillPicker skills={skills} permanent={permanentSkills} once={nextSkills} text={text} onTextChange={onTextChange} onAdd={onAddSkill}/>
          <button type="button" className={`attach-button composer-tools-button ${toolsEnabled?"active":""}`} aria-label={toolsEnabled?"Disable file tools":"Enable file tools"} title={toolsEnabled?"Workspace file tools enabled for this chat":"Enable workspace file tools for this chat"} disabled={busy} onClick={()=>onToolsChange(!toolsEnabled)}><Wrench/></button>
          <button type="button" className={`attach-button composer-tools-button ${webToolsEnabled?"active":""}`} aria-label={webToolsEnabled?"Disable web tools":"Enable web tools"} title={settings?.has_brave_search_key?webToolsEnabled?"Web search and public page reading enabled for this chat":"Enable web search and public page reading for this chat":webToolsEnabled?"Public page reading enabled; add a Brave key in Settings for web search":"Enable public page reading; add a Brave key in Settings for web search"} disabled={busy} onClick={()=>onWebToolsChange(!webToolsEnabled)}><Globe2/></button>
          <ModelPicker providers={settings?.providers || []} providerId={conversation.default_provider} model={conversation.default_model} defaultProviderId={settings?.default_provider} defaultModel={settings?.default_model} disabled={busy} pinning={modelPinning} onOpen={onOpenModels} onSelect={onModelSelect} onPin={onPinModel}/>
          <ThinkingPicker mode={conversation.thinking_mode} modes={thinkingModes} disabled={busy||!thinkingReady} unavailableReason={thinkingUnavailableReason} onChange={onThinkingChange}/>
        </>}
      </div>{compactCount ? <div className="composer-compact-actions">
        {!compacting && <button type="button" className="composer-compact-cancel" onClick={onCancelCompact}>Cancel</button>}
        <button type="button" className="send composer-compact-submit" onClick={compacting ? onStop : onCompact} disabled={!compacting && (compactCount < 2 || busy || !compactProviderId || !compactModel || !compactThinkingReady)}>{compacting ? <Square/> : <Sparkles/>}<span>{compacting ? "Stop" : "Compact"}</span></button>
      </div> : <SendActions action={sendAction} generating={generating} busy={busy} canGenerate={thinkingCanGenerate} hasDraft={!!text.trim() || !!pendingImages.length || !!pendingAttachments.length} canContinue={canContinue} pendingResponse={pendingResponse} onActionChange={onSendActionChange} onActivate={onSend} onStop={onStop}/>}</div>
    </div>
    <p className="composer-hint">{compactCount ? compactCount === 1 ? "Select the last message to compact a range" : compactProviderLocal ? "Selected range stays on this computer" : "External providers receive the selected range" : toolsEnabled || webToolsEnabled ? `${toolsEnabled&&webToolsEnabled?"File and web tools":toolsEnabled?"File tools":"Web tools"} enabled · Results may be sent to the selected model` : `⌘ Enter to run the selected action · ${providerLocal ? "Context stays on this computer" : "External providers receive the active context"}`}</p>
  </div>;
}
