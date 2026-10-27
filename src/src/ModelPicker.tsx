import { useI18n } from "./i18n";
import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { Check, ChevronUp, Star } from "lucide-react";
import type { Provider } from "./model";
import { modelEntries, modelLabel } from "./modelCatalog";
import "./model-picker.css";

type Choice = { providerId: string; model: string };

export function ModelPicker({ providers, providerId, model, defaultProviderId, defaultModel, pinning = false, onOpen, onSelect, onPin, ariaLabel = "Provider and model", disabled = false }: {
  providers: Provider[];
  providerId: string | null | undefined;
  model: string | null | undefined;
  defaultProviderId: string | null | undefined;
  defaultModel: string | null | undefined;
  pinning?: boolean;
  onOpen: () => void;
  onSelect: (providerId: string, model: string) => void;
  onPin?: (providerId: string, model: string, pinned: boolean) => void;
  ariaLabel?: string;
  disabled?: boolean;
}) {
  const {t}=useI18n();
  const [open, setOpen] = useState(false);
  const [highlighted, setHighlighted] = useState(0);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const groups = useMemo(() => providers.map(provider => ({
    provider,
    models: modelEntries(provider).filter(entry => entry.selected),
  })).filter(group => group.models.length), [providers]);
  const choices = useMemo<Choice[]>(() => groups.flatMap(group => group.models.map(entry => ({ providerId: group.provider.id, model: entry.id }))), [groups]);
  const selected = providers.find(provider => provider.id === providerId);
  const selectedName = model ? selected ? modelLabel(selected, model) : model : null;
  const selectedIndex = choices.findIndex(choice => choice.providerId === providerId && choice.model === model);

  useEffect(() => {
    if (!open) return;
    const closeOutside = (event: PointerEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", closeOutside);
    return () => document.removeEventListener("pointerdown", closeOutside);
  }, [open]);
  useEffect(() => { if (disabled) setOpen(false); }, [disabled]);

  function openMenu() {
    setHighlighted(Math.max(0, selectedIndex));
    setOpen(true);
    onOpen();
  }

  function choose(choice: Choice) {
    onSelect(choice.providerId, choice.model);
    setOpen(false);
    trigger.current?.focus();
  }

  function onKeyDown(event: KeyboardEvent) {
    if (event.key === "Escape" && open) {
      event.preventDefault();
      setOpen(false);
      trigger.current?.focus();
    } else if (event.target !== trigger.current) {
      return;
    } else if (event.key === "ArrowUp" || event.key === "ArrowDown") {
      event.preventDefault();
      if (!open) openMenu();
      else if (!choices.length) return;
      else setHighlighted(index => (index + (event.key === "ArrowDown" ? 1 : -1) + choices.length) % choices.length);
    } else if (event.key === "Enter" && open && choices.length) {
      event.preventDefault();
      choose(choices[highlighted] || choices[0]);
    }
  }

  let optionIndex = 0;
  return <div className="model-picker-wrap" ref={root} onKeyDown={onKeyDown}>
    <button ref={trigger} type="button" className="model-picker" aria-label={ariaLabel} aria-haspopup="listbox" aria-expanded={open} disabled={disabled} onClick={() => open ? setOpen(false) : openMenu()} title={model ? `${selected?.name || "Unavailable provider"} · ${selectedName}` : t("Choose model")}>
      <span>{model ? `${selected?.name || "Unavailable provider"} · ${selectedName}` : t("Choose model")}</span><ChevronUp aria-hidden="true"/>
    </button>
    {open && <div className="model-picker-popover" role="listbox" aria-label={t("Available provider models")}>
      {groups.map(group => <div className="model-picker-group" role="group" aria-label={group.provider.name} key={group.provider.id}>
        <div className="model-picker-group-label">{group.provider.local ? t("Local · ") : ""}{group.provider.name}</div>
        {group.models.map(entry => {
          const value = entry.id;
          const index = optionIndex++;
          const isSelected = providerId === group.provider.id && model === value;
          const isDefault = defaultProviderId === group.provider.id && defaultModel === value;
          return <div className={`model-picker-row ${highlighted === index ? "highlighted" : ""}`} key={value} onMouseEnter={() => setHighlighted(index)}>
            <button type="button" role="option" aria-selected={isSelected} className="model-picker-option" onClick={() => choose({ providerId: group.provider.id, model: value })}><span className="model-picker-check" aria-hidden="true">{isSelected && <Check/>}</span><span className="model-picker-name"><span>{entry.displayName}</span></span></button>
            {onPin && <button type="button" className={`model-picker-default ${isDefault ? "selected" : ""}`} aria-label={isDefault ? t("Remove {value0} as default model",{value0:value}) : t("Set {value0} as default model for new conversations",{value0:value})} aria-pressed={isDefault} title={isDefault ? t("Remove default model") : t("Make default for new conversations")} disabled={pinning} onClick={() => onPin(group.provider.id, value, !isDefault)}><Star aria-hidden="true" fill={isDefault ? "currentColor" : "none"}/></button>}
          </div>;
        })}
      </div>)}
      {!groups.length && <div className="model-picker-empty">{t("No models configured. Add one in Providers.")}</div>}
    </div>}
  </div>;
}
