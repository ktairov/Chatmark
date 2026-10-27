import { useI18n } from "./i18n";
import { useState } from "react";
import { Plus, Tag, X } from "lucide-react";
import "./tags.css";

export function tagKey(value: string) { return value.trim().toLowerCase(); }
export function tagSearchValues(query: string): string[] | null {
  const trimmed = query.trim();
  if(trimmed.slice(0,4).toLowerCase()!=="tag:")return null;
  const seen=new Set<string>();
  return trimmed.slice(4).split(",").map(value=>value.trim()).filter(value=>{
    const key=tagKey(value);
    if(!key||seen.has(key))return false;
    seen.add(key);
    return true;
  });
}

export function tagCatalog(items: { tags: string[] }[]) {
  const counts = new Map<string, { name: string; count: number }>();
  for (const item of items) {
    const seen = new Set<string>();
    for (const raw of item.tags) {
      const name = raw.trim();
      const key = tagKey(name);
      if (!key || seen.has(key)) continue;
      seen.add(key);
      const current = counts.get(key);
      counts.set(key, { name: current?.name || name, count: (current?.count || 0) + 1 });
    }
  }
  return [...counts.values()].sort((a, b) => a.name.localeCompare(b.name));
}

export function TagEditor({ tags, catalog, onChange }: { tags: string[]; catalog: string[]; onChange: (tags: string[]) => void }) {
  const {t}=useI18n();
  const [input, setInput] = useState("");
  const [error, setError] = useState("");
  const attached = new Set(tags.map(tagKey));
  const suggestions = catalog.filter(tag => !attached.has(tagKey(tag)) && tagKey(tag).includes(tagKey(input))).slice(0, 8);

  function add(raw: string) {
    const tag = raw.trim();
    if (!tag || tag.length > 64 || /[\x00-\x1f,]/.test(tag)) {
      setError(t("Use 1–64 characters without commas or line breaks."));
      return;
    }
    const existing = catalog.find(value => tagKey(value) === tagKey(tag));
    if (!attached.has(tagKey(tag))) onChange([...tags, existing || tag]);
    setInput(""); setError("");
  }

  return <div className="tag-editor">
    <div className="tag-editor-list">{tags.map(tag => <span className="tag-pill" key={tagKey(tag)}><Tag/>{tag}<button type="button" aria-label={t("Remove {value0} from conversation",{value0:tag})} onClick={() => onChange(tags.filter(value => tagKey(value) !== tagKey(tag)))}><X/></button></span>)}{!tags.length && <small>{t("No tags on this conversation")}</small>}</div>
    <div className="tag-editor-add"><input aria-label={t("New or existing tag")} value={input} onChange={event => { setInput(event.target.value); setError(""); }} onKeyDown={event => { if (event.key === "Enter") { event.preventDefault(); add(input); } }} placeholder={t("Type a new or existing tag")}/><button type="button" onClick={() => add(input)} disabled={!input.trim()}><Plus/>{t("Add")}</button></div>
    {error && <p className="tag-error" role="alert">{error}</p>}
    {!!suggestions.length && <div className="tag-suggestions" aria-label={t("Existing tags")}>{suggestions.map(tag => <button type="button" key={tagKey(tag)} onClick={() => add(tag)}>{tag}</button>)}</div>}
    <p>{t("New tags are created when you add them to a conversation. Save the conversation to keep changes.")}</p>
  </div>;
}
