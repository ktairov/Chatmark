import type { ModelCatalog } from "../api";
import type { AppSettings } from "../model";

// Merge only catalogs. Other settings may have changed while discovery ran.
export function mergeModelCatalogs(
  current: AppSettings,
  source: AppSettings,
  catalogs: ModelCatalog[],
): AppSettings {
  const providers = current.providers.map((provider) => {
    const expected = source.providers.find((value) => value.id === provider.id);
    const catalog = catalogs.find((value) => value.provider_id === provider.id);
    if (
      !catalog ||
      !expected ||
      JSON.stringify(provider) !== JSON.stringify(expected)
    )
      return provider;
    return { ...provider, models: catalog.models };
  });
  return { ...current, providers };
}
