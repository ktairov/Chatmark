import { useI18n } from "./i18n";
import { useRef, type ClipboardEvent } from "react";
import { matchesBinding } from "./keybindings";
import { Paperclip, Sparkles, Square, X } from "lucide-react";
import { ToolsToggle } from "./ToolsToggle";
import { ModelPicker } from "./ModelPicker";
import { ThinkingPicker } from "./ThinkingPicker";
import { SendActions, type SendAction } from "./SendActions";
import { SkillChips, SkillPicker, matchingSkills, removeSkillShortcut, skillShortcutQuery } from "./SkillPicker";
import { ReferencePicker } from "./ReferencePicker";
import type { Skill } from "./api";
import type { AppSettings, Attachment, Conversation, ConversationMeta, Message } from "./model";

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
  referenceItems: ConversationMeta[];
  toolsEnabled: boolean;
  onToolsChange: (enabled:boolean)=>void;
  onAddSkill: (id:string)=>void;
  onRemoveSkill: (id:string)=>void;
  onToggleSkill: (id:string)=>void;
  onTextChange: (value: string) => void;
  onPaste: (event: ClipboardEvent<HTMLTextAreaElement>) => void;
  onRemoveAttachment: (id: string) => void;
  onRemoveImage: (id: string) => void;
  onAttach: () => void;
  onAddReference: (conversation: ConversationMeta, message?: Message) => void;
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
  onSend, onStop, skills, permanentSkills, nextSkills, referenceItems, onAddSkill, onRemoveSkill, onToggleSkill,
  toolsEnabled, onToolsChange,
}: ComposerProps) {
  const {t,locale}=useI18n();
  const inputRef=useRef<HTMLTextAreaElement>(null);
  return <div className={`composer-wrap ${compactCount ? "composer-wrap-compact" : ""}`}>
    <div className="composer">
      {compactCount ? <div className="composer-compact-summary" aria-live="polite"><strong>{t("Compact")}</strong><span>{compactCount === 1 ? t("Choose the other end of the range") : t("{value0} messages · ~{value1} tokens",{value0:compactCount,value1:compactEstimatedTokens.toLocaleString(locale)})}</span></div> : <>
        <SkillChips skills={skills} permanent={permanentSkills} once={nextSkills} onRemove={onRemoveSkill} onToggle={onToggleSkill}/>
        {(!!pendingAttachments.length || !!pendingImages.length) && <div className="pending-attachments">
          {pendingAttachments.map(item => <span className="chip" key={item.id}>{item.kind}: {item.name}<button onClick={() => onRemoveAttachment(item.id)}><X/></button></span>)}
          {pendingImages.map(image => <span className="chip" key={image.id}><img className="pending-image-preview" src={`data:${image.mimeType};base64,${image.data}`} alt=""/>{image.name}<button aria-label={t("Remove {value0}",{value0:image.name})} onClick={() => onRemoveImage(image.id)}><X/></button></span>)}
        </div>}
        <textarea ref={inputRef} autoFocus value={text} onChange={event => onTextChange(event.target.value)} onPaste={onPaste} onKeyDown={event => {
          if(event.defaultPrevented||event.nativeEvent.isComposing||event.nativeEvent.keyCode===229)return;
          // Handle a picker shortcut typed before its capture listener rendered.
          if(event.key==="Enter"&&!event.metaKey&&!event.ctrlKey&&!event.altKey&&event.currentTarget.value!==text){
            const query=skillShortcutQuery(event.currentTarget.value);
            const skill=query===null?null:matchingSkills(skills,query)[0];
            if(skill){event.preventDefault();onAddSkill(skill.id);onTextChange(removeSkillShortcut(event.currentTarget.value));return}
          }
          if(matchesBinding(event.nativeEvent,"chatmark.composer.submit",settings?.keybindings)){event.preventDefault();onSend();return}
          if(matchesBinding(event.nativeEvent,"chatmark.composer.newline",settings?.keybindings)){
            event.preventDefault();
            const input=event.currentTarget;
            input.setRangeText("\n",input.selectionStart,input.selectionEnd,"end");
            onTextChange(input.value);
            return;
          }
          if(event.key==="Enter")event.preventDefault();
        }} placeholder={t("Message the model…")} disabled={generating||busy}/>
      </>}
      <div className="composer-toolbar"><div>
        {compactCount ? <ModelPicker providers={settings?.providers || []} providerId={compactProviderId} model={compactModel} defaultProviderId={settings?.default_provider} defaultModel={settings?.default_model} ariaLabel="Compact model" disabled={compacting} onOpen={onOpenModels} onSelect={onCompactModelSelect}/> : <>
          <button className="attach-button" title={t("Attach a copy")} disabled={busy} onClick={onAttach}><Paperclip/></button>
          <ReferencePicker items={referenceItems} currentId={conversation.id} text={text} onTextChange={onTextChange} onAdd={onAddReference} inputRef={inputRef}/>
          <SkillPicker key={conversation.id} skills={skills} permanent={permanentSkills} once={nextSkills} text={text} onTextChange={onTextChange} onAdd={onAddSkill} inputRef={inputRef}/>
          <ToolsToggle enabled={toolsEnabled} hasSearchKey={!!settings?.has_brave_search_key} disabled={busy} onChange={onToolsChange}/>
          <ModelPicker providers={settings?.providers || []} providerId={conversation.default_provider} model={conversation.default_model} defaultProviderId={settings?.default_provider} defaultModel={settings?.default_model} disabled={busy} pinning={modelPinning} onOpen={onOpenModels} onSelect={onModelSelect} onPin={onPinModel}/>
          <ThinkingPicker mode={conversation.thinking_mode} modes={thinkingModes} disabled={busy||!thinkingReady} unavailableReason={thinkingUnavailableReason} onChange={onThinkingChange}/>
        </>}
      </div>{compactCount ? <div className="composer-compact-actions">
        {!compacting && <button type="button" className="composer-compact-cancel" onClick={onCancelCompact}>{t("Cancel")}</button>}
        <button type="button" className="send composer-compact-submit" onClick={compacting ? onStop : onCompact} disabled={!compacting && (compactCount < 2 || busy || !compactProviderId || !compactModel || !compactThinkingReady)}>{compacting ? <Square/> : <Sparkles/>}<span>{compacting ? t("Stop") : t("Compact")}</span></button>
      </div> : <SendActions action={sendAction} generating={generating} busy={busy} canGenerate={thinkingCanGenerate} hasDraft={!!text.trim() || !!pendingImages.length || !!pendingAttachments.length} canContinue={canContinue} pendingResponse={pendingResponse} onActionChange={onSendActionChange} onActivate={onSend} onStop={onStop}/>}</div>
    </div>
    <p className="composer-hint">{compactCount ? compactCount === 1 ? t("Select the last message to compact a range") : compactProviderLocal ? t("Selected range stays on this computer") : t("External providers receive the selected range") : toolsEnabled ? t("Tools enabled · Results may be sent to the selected model") : t("⌘ Enter to run the selected action · {value0}",{value0:providerLocal ? t("Context stays on this computer") : t("External providers receive the active context")})}</p>
  </div>;
}
