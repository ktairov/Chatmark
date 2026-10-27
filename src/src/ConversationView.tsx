import { useI18n } from "./i18n";
import type { ReactNode, RefObject } from "react";
import { ChevronRight, GitBranch, Sparkles } from "lucide-react";
import { MessageCard } from "./ConversationMessage";
import { CompactSize, compactSourceCharacters } from "./CompactSize";
import type { ToolActivity } from "./api";
import type { Conversation, Message } from "./model";
import "./streaming-scroll.css";

type ConversationViewProps = {
  conversation: Conversation;
  messages: Message[];
  messagesRef: RefObject<HTMLDivElement | null>;
  systemOpen: boolean;
  documentActions?: ReactNode;
  compacting: boolean;
  compactSelection: string[];
  streamingMessage: Message;
  toolActivity: ToolActivity[];
  streamingToolMessageId?: string;
  activeToolMessageId?: string;
  generating: boolean;
  generationStatus?: string;
  editingMessage: Pick<Message, "id" | "content" | "role"> | null;
  busy: boolean;
  onParentClick: () => void;
  onToggleSystem: () => void;
  onSystemChange: (text: string) => void;
  onSystemSave: () => void;
  onEditingChange: (id: string, text: string) => void;
  onEditingSave: () => void;
  onEditingCancel: () => void;
  onSelectCompact: (id: string) => void;
  onRestoreCompact: (id: string) => void;
  onContinue: (message: Message) => void;
  onRegenerate: (message: Message) => void;
  onEdit: (message: Message) => void;
  onDelete: (message: Message) => void;
  onFork: (id: string) => void;
  onOpenLinkError: (error: unknown) => void;
  onOpenReference: (conversationId: string, messageId: string | null) => void;
  children?: ReactNode;
};

export function ConversationView({
  conversation, messages, messagesRef, systemOpen, documentActions, compacting, compactSelection, streamingMessage, toolActivity, streamingToolMessageId, activeToolMessageId,
  generating, generationStatus, editingMessage, busy, onParentClick, onToggleSystem, onSystemChange, onSystemSave,
  onEditingChange, onEditingSave, onEditingCancel, onSelectCompact, onRestoreCompact, onContinue,
  onRegenerate, onEdit, onDelete, onFork, onOpenLinkError, onOpenReference, children,
}: ConversationViewProps) {
  const {t}=useI18n();
  return <div className="conversation-pane">
    <div className="conversation-meta">
      {conversation.article_source && <button onClick={()=>onOpenReference(conversation.article_source!.conversation_id,null)}><GitBranch/>{t("Source conversation")}</button>}
      {conversation.parent_conversation_id && <button title={t("Forked at message {value0}",{value0:conversation.forked_from_message_id || t("unknown")})} onClick={onParentClick}><GitBranch/>{t("Parent conversation")}</button>}
      <div className="conversation-meta-row">
        <button onClick={onToggleSystem}><ChevronRight className={systemOpen ? "rotated" : ""}/>{t("System prompt")}</button>
        {documentActions}
      </div>
      {systemOpen && <textarea value={conversation.system_prompt} placeholder={t("Instructions applied to this conversation")} readOnly={conversation.archived || busy} onChange={event => onSystemChange(event.target.value)} onBlur={() => !conversation.archived && !busy && onSystemSave()}/>}
    </div>
    <div className="messages" ref={messagesRef} data-streaming={generating || compacting}>
      {messages.length ? messages.map(message => {
        if (compacting && compactSelection.includes(message.id)) return compactSelection[0] === message.id
          ? <MessageCard key="compact-stream" streaming generationStatus={generationStatus} message={streamingMessage} onEdit={() => {}} onDelete={() => {}} onFork={() => {}} onOpenLinkError={onOpenLinkError}/>
          : null;
        const inputCharacters = message.role === "summary" ? compactSourceCharacters(conversation.messages, message) : undefined;
        return <MessageCard key={message.id} message={message} headerExtra={inputCharacters !== undefined ? <CompactSize input={inputCharacters} content={message.content}/> : undefined} conversationId={conversation.id} readOnly={conversation.archived || busy} toolActivity={toolActivity.filter(item=>item.message_id===message.id)} toolActivityActive={activeToolMessageId===message.id}
          generationStatus={activeToolMessageId===message.id?generationStatus:undefined} selected={compactSelection.includes(message.id)} editing={!conversation.archived && editingMessage?.id === message.id ? editingMessage.content : undefined}
          editingBusy={busy} onEditingChange={text => onEditingChange(message.id, text)} onEditingSave={onEditingSave}
          onEditingCancel={onEditingCancel} onSelect={message.role !== "summary" ? () => onSelectCompact(message.id) : undefined}
          onRestore={message.role === "summary" ? () => onRestoreCompact(message.id) : undefined}
          onContinue={message.role === "assistant" && message.interrupted ? () => onContinue(message) : undefined}
          onRegenerate={message.role === "assistant" ? () => onRegenerate(message) : undefined}
          onEdit={() => onEdit(message)} onDelete={() => onDelete(message)} onFork={() => onFork(message.id)} onOpenLinkError={onOpenLinkError} onOpenReference={onOpenReference}/>;
      }) : !generating && <div className="welcome"><div className="welcome-icon"><Sparkles/></div><h1>{t("Start a lasting conversation")}</h1><p>{t("Messages are stored as readable Markdown on your computer. You can edit, branch, compact, and archive them at any time.")}</p></div>}
      {generating && <MessageCard conversationId={conversation.id} streaming generationStatus={generationStatus} message={streamingMessage} toolActivity={toolActivity.filter(item=>item.message_id===streamingToolMessageId)} toolActivityActive onEdit={() => {}} onDelete={() => {}} onFork={() => {}} onOpenLinkError={onOpenLinkError}/>}
    </div>
    {children}
  </div>;
}
