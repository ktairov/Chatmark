import type { ModelCatalog } from "../api";
import type { AppSettings } from "../model";

// A discovered catalog is ephemeral. `provider.models` is the user's selection.
export function mergeModelCatalogs(
  current: AppSettings,
  source: AppSettings,
  catalogs: ModelCatalog[],
): Record<string, string[]> {
  const available: Record<string, string[]> = {};
  current.providers.forEach((provider) => {
    const expected = source.providers.find((value) => value.id === provider.id);
    const catalog = catalogs.find((value) => value.provider_id === provider.id);
    if (
      !catalog ||
      !expected ||
      JSON.stringify(provider) !== JSON.stringify(expected)
    )
      return;
    available[provider.id] = catalog.models;
  });
  return available;
}
