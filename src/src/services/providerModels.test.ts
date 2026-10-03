import { describe, expect, it } from "vitest";
import { mergeModelCatalogs } from "./providerModels";
import { settingsFixture } from "../test/fixtures";

describe("background model discovery", () => {
  it("preserves newer workspace, appearance and default model settings", () => {
    const current = {
      ...settingsFixture,
      workspace_root: "/workspace/two",
      day_theme: "nord",
      default_model: "new-default",
    };
    const next = mergeModelCatalogs(current, settingsFixture, [
      { provider_id: "ollama", models: ["new-model"] },
    ]);
    expect(next).toEqual({ollama:["new-model"]});
    expect(current.providers[0].models).toEqual(["old-model"]);
  });
  it("ignores a catalog after the provider was edited or removed", () => {
    const changed = {
      ...settingsFixture,
      providers: [
        { ...settingsFixture.providers[0], base_url: "http://other-host/v1" },
      ],
    };
    expect(
      mergeModelCatalogs(changed, settingsFixture, [
        { provider_id: "ollama", models: ["outdated"] },
      ]),
    ).toEqual({});
    const removed = { ...settingsFixture, providers: [] };
    expect(
      mergeModelCatalogs(removed, settingsFixture, [
        { provider_id: "ollama", models: ["outdated"] },
      ]),
    ).toEqual({});
  });
});
