import type { Provider, ProviderModelOption } from "./model";

export type ModelEntry = {
  id: string;
  displayName: string;
  nameSource: "catalog" | "saved" | "id";
  selected: boolean;
};

export function modelLabel(provider: Pick<Provider, "models" | "model_names">, id: string): string {
  return provider.model_names?.[id]?.trim() || id;
}

export function modelEntries(provider: Pick<Provider, "models" | "model_names">, catalog: ProviderModelOption[] = []): ModelEntry[] {
  const selected = new Set(provider.models);
  const entries = new Map<string, ModelEntry>();
  for (const model of catalog) {
    const id = model.id.trim();
    if (!id) continue;
    const name = model.name.trim();
    const saved = provider.model_names?.[id]?.trim();
    entries.set(id, {
      id,
      displayName: name && name !== id ? name : saved || id,
      nameSource: name && name !== id ? "catalog" : saved ? "saved" : "id",
      selected: selected.has(id),
    });
  }
  for (const id of selected) {
    if (entries.has(id)) continue;
    const saved = provider.model_names?.[id]?.trim();
    entries.set(id, {id, displayName: saved || id, nameSource: saved ? "saved" : "id", selected: true});
  }
  return [...entries.values()];
}
