import { useI18n } from "./i18n";
import { useEffect, useRef, useState, type RefObject } from "react";
import { AtSign, ChevronRight } from "lucide-react";
import { api } from "./api";
import type { ConversationMeta, Message } from "./model";
import "./reference-picker.css";

export function referenceQuery(text: string): string | null {
  return text.match(/(?:^|\s)@([^@\\\n]*)$/)?.[1] ?? null;
}

export function ReferencePicker({ items, currentId, text, onTextChange, onAdd, inputRef }: {
  items: ConversationMeta[];
  currentId: string;
  text: string;
  onTextChange: (value: string) => void;
  onAdd: (conversation: ConversationMeta, message?: Message) => void;
  inputRef: RefObject<HTMLTextAreaElement | null>;
}) {
  const {t}=useI18n();
  const root = useRef<HTMLDivElement>(null);
  const loadSequence = useRef(0);
  const [dismissed, setDismissed] = useState<string | null>(null);
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [messages, setMessages] = useState<Message[]>([]);
  const [error, setError] = useState("");
  const [active, setActive] = useState(0);
  const query = referenceQuery(text);
  const visible = query !== null && dismissed !== text;
  const candidates = items.filter(item => item.id !== currentId && !item.encrypted && item.title.toLowerCase().includes((query || "").toLowerCase())).slice(0, 30);
  const expanded = candidates.find(item => item.id === expandedId);
  const options = candidates.flatMap(item => [
    { conversation: item, message: undefined as Message | undefined },
    ...(item.id === expandedId ? messages.map(message => ({ conversation: item, message })) : []),
  ]);
  const activeIndex=Math.min(active,Math.max(0,options.length-1));
  useEffect(()=>{++loadSequence.current;setActive(0);setExpandedId(null);setMessages([]);setError("")},[query,currentId,visible]);
  useEffect(()=>{if(visible)root.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({block:"nearest"})},[activeIndex,visible,options.length]);
  const choose = (conversation: ConversationMeta, message?: Message) => {
    onAdd(conversation, message);
    onTextChange(text.replace(/(^|\s)@[^@\n]*$/, "$1"));
    setExpandedId(null);
    setMessages([]);
    setActive(0);
    inputRef.current?.focus();
  };
  const expand = async (conversation: ConversationMeta) => {
    const request = ++loadSequence.current;
    if (expandedId === conversation.id) { setExpandedId(null); setMessages([]);setActive(candidates.findIndex(item=>item.id===conversation.id)); return; }
    setActive(options.findIndex(option=>option.conversation.id===conversation.id&&!option.message));
    setExpandedId(conversation.id);
    setMessages([]);
    setError("");
    try {
      const loaded = await api.load(conversation.id);
      if (request === loadSequence.current) setMessages(loaded.messages.filter(message => message.state === "active" && message.role !== "tool"));
    } catch (cause) {
      if (request === loadSequence.current) setError(cause instanceof Error ? cause.message : String(cause));
    }
  };
  useEffect(() => {
    if (!visible) return;
    const outside = (event: PointerEvent) => { if (!root.current?.contains(event.target as Node) && event.target !== inputRef.current) setDismissed(text); };
    document.addEventListener("pointerdown", outside);
    return () => document.removeEventListener("pointerdown", outside);
  }, [visible, text, inputRef]);
  useEffect(() => {
    if (!visible) return;
    const keyboard = (event: KeyboardEvent) => {
      if (event.isComposing||event.metaKey||event.ctrlKey||event.altKey||(event.target !== inputRef.current&&!root.current?.contains(event.target as Node))) return;
      if (event.key === "Escape") { event.preventDefault();event.stopPropagation(); setDismissed(text);inputRef.current?.focus(); }
      else if (event.key === "ArrowDown"||event.key === "ArrowUp") { event.preventDefault();event.stopPropagation(); setActive(options.length?(activeIndex+(event.key==="ArrowDown"?1:-1)+options.length)%options.length:0); }
      else if (event.key === "ArrowRight"&&options.length) {event.preventDefault();event.stopPropagation();const option=options[activeIndex];if(expandedId!==option.conversation.id)void expand(option.conversation);}
      else if (event.key === "ArrowLeft"&&expanded) {event.preventDefault();event.stopPropagation();void expand(expanded);}
      else if (event.key === "Enter" && !event.metaKey && !event.ctrlKey && options.length) {
        event.preventDefault();
        event.stopPropagation();
        const option = options[activeIndex];
        choose(option.conversation, option.message);
      }
    };
    document.addEventListener("keydown", keyboard, true);
    return () => document.removeEventListener("keydown", keyboard, true);
  }, [visible, text, options, active, inputRef]);
  return <div className="reference-picker-anchor" ref={root}>
    <button type="button" className="attach-button" title={t("Reference a conversation or message (@)")} aria-label={t("Add reference")} onClick={() => { setDismissed(null); if (query === null) onTextChange(`${text}${text && !/\s$/.test(text) ? " " : ""}@`); inputRef.current?.focus(); }}><AtSign/></button>
    {visible && <div className="reference-picker-menu" role="listbox" aria-label={t("Conversation references")}>
      <p className="reference-picker-heading">{t("Reference a conversation or message")}</p>
      {candidates.map(item => <div key={item.id} className="reference-picker-group">
        <div className="reference-picker-row">
          <button type="button" role="option" aria-selected={options[activeIndex]?.conversation.id === item.id && !options[activeIndex]?.message} onMouseEnter={()=>setActive(options.findIndex(option=>option.conversation.id===item.id&&!option.message))} onClick={() => choose(item)} title={item.title}>{item.title}</button>
          <button type="button" className="reference-picker-expand" aria-label={t("Show messages in {value0}",{value0:item.title})} onClick={() => void expand(item)}><ChevronRight className={expandedId === item.id ? "expanded" : ""}/></button>
        </div>
        {expandedId === item.id && messages.map(message => <button type="button" role="option" className="reference-picker-message" aria-selected={options[activeIndex]?.message?.id === message.id} key={message.id} onMouseEnter={()=>setActive(options.findIndex(option=>option.message?.id===message.id))} onClick={() => choose(item, message)}><strong>{message.role}</strong> {message.content.replace(/\s+/g, " ").slice(0, 110) || t("Empty message")}</button>)}
      </div>)}
      {!candidates.length && <p>{t("No matching conversations")}</p>}
      {expanded && !messages.length && !error && <p>{t("No messages in this conversation")}</p>}
      {error && <p role="alert">{error}</p>}
    </div>}
  </div>;
}
