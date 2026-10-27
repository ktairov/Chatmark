import { useI18n } from "./i18n";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Check, ChevronRight, Plus, RefreshCw, Search, Settings2, Trash2, X } from "lucide-react";
import { api } from "./api";
import { errorMessage, type Provider, type ProviderInput, type ProviderKind, type ProviderModelOption, type SettingsInput } from "./model";
import { modelEntries, modelLabel } from "./modelCatalog";
import { ChatgptAccount } from "./ChatgptAccount";
import "./provider-settings.css";

const labels: Record<ProviderKind, string> = {
  ollama: "Ollama", openrouter: "OpenRouter", openai: "OpenAI", chatgpt: "ChatGPT Plan",
  anthropic: "Anthropic Claude", gemini: "Google Gemini", openai_compatible: "OpenAI-compatible",
};
const bases: Record<ProviderKind, string> = {
  ollama: "http://127.0.0.1:11434/v1", openrouter: "https://openrouter.ai/api/v1",
  openai: "https://api.openai.com/v1", chatgpt: "https://api.openai.com/v1", anthropic: "https://api.anthropic.com/v1",
  gemini: "https://generativelanguage.googleapis.com/v1beta", openai_compatible: "",
};
const thinking: Record<ProviderKind, string[]> = {
  ollama: ["auto"], openrouter: ["auto"], openai: ["auto"], chatgpt: ["auto"],
  anthropic: ["auto", "off", "low", "medium", "high", "max"],
  gemini: ["auto", "off", "low", "medium", "high", "max"], openai_compatible: ["auto"],
};

export const newProvider = (): ProviderInput => ({
  id: crypto.randomUUID(), name: "Ollama", kind: "ollama", base_url: bases.ollama,
  api_key: "", remove_api_key: false, models: [], default_model: null,
  model_names: {}, headers: {}, timeout_seconds: 120, thinking_modes: thinking.ollama, local: true, context_windows: {},
});

type Props = {
  draft: SettingsInput;
  saved: Provider[];
  availableModels?: Record<string, string[]>;
  onChange: (next: SettingsInput) => void;
};

export function ProviderSettings({ draft, saved, availableModels = {}, onChange }: Props) {
  const {t}=useI18n();
  const draftRef = useRef(draft);
  draftRef.current = draft;
  const [selectedId, setSelectedId] = useState<string | null>(draft.providers[0]?.id || null);
  const [editing, setEditing] = useState(false);
  const [query, setQuery] = useState("");
  const [showSelected, setShowSelected] = useState(false);
  const [catalogs, setCatalogs] = useState<Record<string, ProviderModelOption[]>>({});
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState("");
  const detailsRef = useRef<HTMLDivElement>(null);
  const catalogScroll = useRef<number|null>(null);
  const [manualModel, setManualModel] = useState("");
  const [accountRevision, setAccountRevision] = useState(0);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<{passed:boolean;message:string}|null>(null);
  const testRevision = useRef(0);
  const selected = draft.providers.find(provider => provider.id === selectedId) || null;
  const selectedIndex = draft.providers.findIndex(provider => provider.id === selectedId);
  const savedProvider = saved.find(provider => provider.id === selectedId);
  const selectedModels = selected?.models || [];
  const backgroundCatalog = selected && savedProvider && selected.kind === savedProvider.kind && selected.base_url === savedProvider.base_url && !selected.api_key && !selected.remove_api_key && JSON.stringify(selected.headers) === JSON.stringify(savedProvider.headers)
    ? availableModels[selected.id || ""]?.map(id => ({id, name:id})) : undefined;
  const catalog = selected ? catalogs[selected.id || ""] || backgroundCatalog : undefined;
  useLayoutEffect(()=>{
    // Catalog rows must not move the controls above them via native scroll anchoring.
    if(detailsRef.current&&catalogScroll.current!==null)detailsRef.current.scrollTop=catalogScroll.current;
    catalogScroll.current=null;
  },[loading,catalog,loadError]);
  const models = useMemo(() => {
    if (!selected) return [];
    const entries = modelEntries(selected, catalog);
    return selected.kind === "chatgpt" ? entries : entries.sort((a, b) => (selected.kind === "openrouter" ? a.displayName.localeCompare(b.displayName) : a.id.localeCompare(b.id)) || a.id.localeCompare(b.id));
  }, [catalog, selectedModels, selected?.kind, selected?.model_names]);
  const filtered = models.filter(model => (!showSelected || model.selected) && `${model.displayName} ${model.id}`.toLowerCase().includes(query.trim().toLowerCase()));

  const testModel=selected?.default_model||selectedModels[0]||"";
  useEffect(() => { setQuery(""); setShowSelected(false); setLoadError(""); }, [selectedId]);
  useEffect(()=>{setTestResult(null);setTesting(false);testRevision.current++;return()=>{testRevision.current++;};},[selectedId,testModel]);

  function accountChanged() {
    if(!selected)return;
    testRevision.current++;setTesting(false);setTestResult(null);setLoadError("");
    setCatalogs(current=>{const next={...current};delete next[selected.id!];return next;});
    replaceProvider({...selected,models:[],model_names:{},default_model:null});
  }

  async function testConnection() {
    if(!selected?.id)return;
    const model=selected.default_model||selected.models[0];
    if(!model)return;
    const revision=++testRevision.current;setTesting(true);setTestResult(null);setLoadError("");
    try {const result=await api.chatgptTestConnection(selected.id,model);if(testRevision.current===revision)setTestResult({passed:true,message:result.message});}
    catch(error){if(testRevision.current===revision)setTestResult({passed:false,message:errorMessage(error)});}
    finally {if(testRevision.current===revision)setTesting(false);}
  }

  function replaceProvider(next: ProviderInput) {
    if (selected && (next.kind !== selected.kind || next.base_url !== selected.base_url || next.api_key !== selected.api_key || next.remove_api_key !== selected.remove_api_key || JSON.stringify(next.headers) !== JSON.stringify(selected.headers))) {
      setCatalogs(current => { const updated = { ...current }; delete updated[selected.id || ""]; return updated; });
    }
    const clearDefault = selected && next.models.length === 0 && draft.default_provider === selected.id;
    onChange({ ...draft, providers: draft.providers.map((provider, index) => index === selectedIndex ? next : provider), default_provider: clearDefault ? null : draft.default_provider, default_model: clearDefault ? null : draft.default_model });
  }

  function addProvider() {
    const provider = newProvider();
    onChange({ ...draft, providers: [...draft.providers, provider] });
    setSelectedId(provider.id || null);
    setEditing(true);
  }

  async function removeProvider() {
    if (!selected || !window.confirm(t("Remove {value0}? Conversations will keep their text, but this connection will no longer be available.{value1}",{value0:selected.name,value1:savedProvider?.kind==="chatgpt" ? t(" This also signs out its ChatGPT account immediately, even if settings are later cancelled.") : ""}))) return;
    if(savedProvider?.kind==="chatgpt"){
      try {const result=await api.chatgptSignOut(savedProvider.id);setAccountRevision(value=>value+1);if(result.warning&&!window.confirm(t("{value0}\nRemove the provider connection?",{value0:result.warning})))return;}
      catch(error){setLoadError(errorMessage(error));return;}
    }
    const remaining = draft.providers.filter(provider => provider.id !== selected.id);
    const clearDefault = draft.default_provider === selected.id;
    onChange({ ...draft, providers: remaining, default_provider: clearDefault ? null : draft.default_provider, default_model: clearDefault ? null : draft.default_model });
    setSelectedId(remaining[0]?.id || null);
  }

  function toggleModel(model: string) {
    if (!selected) return;
    const enabled = selectedModels.includes(model);
    const nextModels = enabled ? selectedModels.filter(item => item !== model) : [...selectedModels, model];
    const model_names = {...selected.model_names};
    if (enabled) delete model_names[model];
    else {
      const name = models.find(item => item.id === model)?.displayName;
      if (name && name !== model) model_names[model] = name;
    }
    const nextProvider = { ...selected, models: nextModels, model_names, default_model: selected.default_model === model && enabled ? (nextModels[0] || null) : selected.default_model || (!enabled ? model : null) };
    const clearDefault = enabled && draft.default_provider === selected.id && draft.default_model === model;
    onChange({ ...draft, providers: draft.providers.map((provider, index) => index === selectedIndex ? nextProvider : provider), default_provider: clearDefault ? null : draft.default_provider, default_model: clearDefault ? null : draft.default_model });
  }

  function setContextWindow(model: string, raw: string) {
    if (!selected) return;
    const context_windows = { ...selected.context_windows };
    const limit = Number(raw);
    if (Number.isSafeInteger(limit) && limit > 0) context_windows[model] = limit;
    else delete context_windows[model];
    replaceProvider({ ...selected, context_windows });
  }

  async function loadModels() {
    if (!selected) return;
    catalogScroll.current=detailsRef.current?.scrollTop??null;
    setLoading(true); setLoadError("");
    const revision=testRevision.current;
    try {
      const result = await api.previewProviderModels(selected);
      const current = draftRef.current;
      const provider = current.providers.find(item => item.id === selected.id);
      if (revision===testRevision.current && provider && provider.kind === selected.kind && provider.base_url === selected.base_url && provider.api_key === selected.api_key && provider.remove_api_key === selected.remove_api_key && JSON.stringify(provider.headers) === JSON.stringify(selected.headers)) {
        setCatalogs(catalogs => ({ ...catalogs, [selected.id || ""]: result }));
        const names = {...provider.model_names};
        const discovered = new Map(result.map(model => [model.id, model.name]));
        for (const id of provider.models) {
          const name = discovered.get(id);
          if (name && name !== id) names[id] = name;
        }
        if (JSON.stringify(names) !== JSON.stringify(provider.model_names || {})) {
          onChange({...current, providers: current.providers.map(item => item.id === provider.id ? {...item, model_names: names} : item)});
        }
      }
    } catch (error) { if(revision===testRevision.current)setLoadError(errorMessage(error)); }
    finally {
      // Capture the current position, including any scrolling while the request was pending.
      catalogScroll.current=detailsRef.current?.scrollTop??null;
      setLoading(false);
    }
  }

  const defaultValue = draft.default_provider && draft.default_model ? JSON.stringify([draft.default_provider, draft.default_model]) : "";
  return <div className="provider-settings">
    <div className="settings-title provider-heading"><div><h3>{t("Providers")}</h3><p>{t("Add a connection, then choose only the models you use.")}</p></div><button onClick={addProvider}><Plus/>{" "}{t("Add provider")}</button></div>
    <div className="provider-default"><label htmlFor="new-chat-model">{t("Default model for new conversations")}</label><select id="new-chat-model" value={defaultValue} onChange={event => {
      const [providerId, model] = event.target.value ? JSON.parse(event.target.value) as [string, string] : [null, null];
      onChange({ ...draft, default_provider: providerId, default_model: model });
    }}><option value="">{t("Choose when starting a chat")}</option>{draft.providers.filter(provider => provider.id && provider.models.length).map(provider => <optgroup key={provider.id!} label={provider.name}>{provider.models.map(model => <option key={model} value={JSON.stringify([provider.id, model])}>{modelLabel(provider, model)}</option>)}</optgroup>)}</select></div>
    <div className="provider-browser">
      <nav className="provider-nav" aria-label={t("Connections")}>{draft.providers.map(provider => <button key={provider.id} className={selectedId === provider.id ? "selected" : ""} onClick={() => setSelectedId(provider.id || null)}><span className="provider-nav-name">{provider.name}<small>{labels[provider.kind]} · {provider.models.length}{" "}{t("selected")}</small></span><ChevronRight/></button>)}{!draft.providers.length && <p>{t("No providers yet. Add one to get started.")}</p>}</nav>
      <div className="provider-details" ref={detailsRef}>{selected ? <>
        <div className="provider-summary"><div><h4>{selected.name}</h4>{selected.kind!=="chatgpt" && <p>{selected.base_url || t("Set a Base URL to load models")}</p>}</div><button onClick={() => setEditing(true)}><Settings2/>{" "}{t("Configure")}</button></div>
        {loadError && <p className="provider-error" role="alert">{loadError}</p>}
        {selected.kind==="chatgpt" && <ChatgptAccount key={`${selected.id}:${savedProvider?.kind==="chatgpt"}:${accountRevision}`} providerId={selected.id!} saved={savedProvider?.kind==="chatgpt"} onAccountChange={accountChanged}/>}
        {(selected.kind!=="chatgpt"||savedProvider?.kind==="chatgpt") && <>
        <div className="provider-model-bar"><div className="provider-search"><Search/><input aria-label={t("Search models")} value={query} onChange={event => setQuery(event.target.value)} placeholder={t("Search available models…")}/></div><button title={t("Refresh model catalog")} aria-label={t("Refresh models")} onClick={() => void loadModels()} disabled={loading || !selected.base_url}><RefreshCw className={loading ? "spinning" : ""}/></button></div>
        <div className="provider-model-meta"><span>{catalog ? t("{value0} available · ",{value0:catalog.length}) : ""}{selectedModels.length}{" "}{t("selected")}</span>{!catalog ? <button onClick={() => void loadModels()} disabled={loading || !selected.base_url}>{loading ? t("Loading…") : t("Load catalog")}</button> : <button onClick={() => setShowSelected(value => !value)} className={showSelected ? "active" : ""}>{showSelected ? t("Show all") : t("Selected only")}</button>}</div>
        {!catalog && !selectedModels.length && !loading && <div className="provider-empty"><p>{t("Load the catalog to choose models from this provider.")}</p><button onClick={() => void loadModels()} disabled={!selected.base_url}>{t("Load available models")}</button></div>}
        <div className="provider-model-list">{filtered.map(model => <label key={model.id} className="provider-model-row"><input type="checkbox" checked={model.selected} onChange={() => toggleModel(model.id)}/><span className="provider-model-label" title={model.id}><strong>{model.displayName}</strong>{model.displayName !== model.id && <small>{model.id}</small>}</span>{model.selected && <Check/>}</label>)}{(catalog || selectedModels.length > 0) && !filtered.length && <p className="provider-no-results">{t("No models match this search.")}</p>}</div>
        {selected.kind!=="chatgpt"&&<form className="provider-manual" onSubmit={event => { event.preventDefault(); const model = manualModel.trim(); if (model && !selectedModels.includes(model)) toggleModel(model); setManualModel(""); }}><input aria-label={t("Model ID")} placeholder={t("Or enter a model ID manually")} value={manualModel} onChange={event => setManualModel(event.target.value)}/><button disabled={!manualModel.trim()}>{t("Add")}</button></form>}
        {!!selectedModels.length && <div className="provider-model-choice"><label className="provider-specific-default">{t("Preferred model for this provider")}<select value={selected.default_model || ""} onChange={event => replaceProvider({ ...selected, default_model: event.target.value || null })}><option value="">{t("No preference")}</option>{selectedModels.map(model => <option key={model} value={model}>{modelLabel(selected, model)}</option>)}</select></label>
          {selected.kind==="chatgpt"&&<button className={`provider-test${testResult?testResult.passed?" passed":" failed":""}`} aria-label={t("Test connection")} aria-live="polite" title={testResult?.message || t("Sends a short request using this model and consumes ChatGPT plan usage. No conversation content is sent.")} disabled={testing} onClick={()=>void testConnection()}>{testing ? t("Testing…") : testResult ? testResult.passed ? t("Passed") : t("Failed") : t("Test")}</button>}
        </div>}
        {!!selectedModels.length && <details className="provider-context-overrides"><summary>{t("Context window overrides")}</summary><p>{t("Optional fallback when the provider does not report its allocated context. Tokens, not characters.")}</p>{selectedModels.map(model => <label key={model}><span title={model}>{model}</span><input type="number" min="1" step="1" placeholder={t("Unknown")} aria-label={t("Context window for {value0}",{value0:model})} value={selected.context_windows?.[model] || ""} onChange={event => setContextWindow(model, event.target.value)}/></label>)}</details>}
        </>}
      </> : <div className="provider-empty"><p>{t("Select a provider or add a new one.")}</p></div>}</div>
    </div>
    {editing && selected && <div className="modal-backdrop provider-editor-backdrop" onMouseDown={event => event.target === event.currentTarget && setEditing(false)}><section className="provider-editor" role="dialog" aria-modal="true" aria-label={t("Configure provider")}><header><h3>{t("Configure provider")}</h3><button className="icon" aria-label={t("Close")} onClick={() => setEditing(false)}><X/></button></header><div className="provider-editor-body">
      <label>{t("Provider type")}<select disabled={savedProvider?.kind==="chatgpt"} value={selected.kind} onChange={event => { const kind = event.target.value as ProviderKind; replaceProvider({ ...selected, kind, name: selected.name === labels[selected.kind] ? labels[kind] : selected.name, base_url: bases[kind], thinking_modes: thinking[kind], local: kind === "ollama", models: [], model_names: {}, default_model: null, ...(kind==="chatgpt"?{api_key:"",remove_api_key:true,headers:{}}:{}) }); }}>{Object.entries(labels).map(([id, label]) => <option key={id} value={id}>{label}</option>)}</select></label>
      <label>{t("Connection name")}<input value={selected.name} onChange={event => replaceProvider({ ...selected, name: event.target.value })}/></label>
      {selected.kind!=="chatgpt" && <label>{t("Base URL")}<input value={selected.base_url} onChange={event => replaceProvider({ ...selected, base_url: event.target.value })}/></label>}
      {selected.kind!=="chatgpt" && <>
        {selected.kind !== "ollama" && <label>{t("API key")}<input type="password" autoComplete="off" placeholder={savedProvider?.has_api_key && !selected.remove_api_key ? t("Saved — leave blank to keep") : t("Enter API key")} value={selected.api_key || ""} onChange={event => replaceProvider({ ...selected, api_key: event.target.value, remove_api_key: false })}/></label>}
        {savedProvider?.has_api_key && <label className="provider-checkbox"><input type="checkbox" checked={selected.remove_api_key} onChange={event => replaceProvider({ ...selected, remove_api_key: event.target.checked, api_key: "" })}/>{" "}{t("Remove saved API key")}</label>}
        <details className="provider-advanced"><summary>{t("Advanced settings")}</summary><label>{t("Timeout, seconds")}<input type="number" min="1" value={selected.timeout_seconds} onChange={event => replaceProvider({ ...selected, timeout_seconds: Number(event.target.value) || 120 })}/></label><label>{t("Extra headers, one per line")}<textarea rows={3} value={Object.entries(selected.headers).map(([key, value]) => `${key}: ${value}`).join("\n")} onChange={event => replaceProvider({ ...selected, headers: Object.fromEntries(event.target.value.split("\n").map(line => { const separator = line.indexOf(":"); return separator > 0 ? [line.slice(0, separator).trim(), line.slice(separator + 1).trim()] : []; }).filter(parts => parts.length === 2)) })}/></label><label className="provider-checkbox"><input type="checkbox" checked={selected.local} onChange={event => replaceProvider({ ...selected, local: event.target.checked })}/>{" "}{t("Local connection")}</label></details>
      </>}
    </div><footer><button className="danger-link" onClick={removeProvider}><Trash2/>{" "}{t("Remove provider")}</button><span/><button className="primary" onClick={() => setEditing(false)}>{t("Done")}</button></footer></section></div>}
  </div>;
}
