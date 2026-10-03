import { describe, expect, it } from "vitest";
import { modelEntries, modelLabel } from "./modelCatalog";
import { settingsFixture } from "./test/fixtures";

const provider = settingsFixture.providers[0];

describe("model names", () => {
  it("keeps request IDs separate from catalog names and selection", () => {
    const entries = modelEntries(provider, [{id:"new-model",name:"New Human Name"}]);
    expect(entries).toEqual([
      {id:"new-model",displayName:"New Human Name",nameSource:"catalog",selected:false},
      {id:"old-model",displayName:"old-model",nameSource:"id",selected:true},
    ]);
  });

  it("uses a saved name when a selected model is absent from the catalog", () => {
    const named = {...provider,model_names:{"old-model":"Friendly Name"}};
    expect(modelEntries(named)).toEqual([{id:"old-model",displayName:"Friendly Name",nameSource:"saved",selected:true}]);
    expect(modelLabel(named,"old-model")).toBe("Friendly Name");
  });
});
