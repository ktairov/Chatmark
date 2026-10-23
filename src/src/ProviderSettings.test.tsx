// @vitest-environment jsdom
import { act, useState } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ProviderSettings } from "./ProviderSettings";
import { api } from "./api";
import { deferred, settingsFixture } from "./test/fixtures";
import type { Provider, SettingsInput } from "./model";

vi.mock("./api", () => ({ api: { previewProviderModels: vi.fn(),chatgptSession:vi.fn(),chatgptTestConnection:vi.fn(),chatgptSignOut:vi.fn() } }));

let host: HTMLDivElement;
let root: Root;
let latest: SettingsInput;
const initial = (): SettingsInput => ({ ...structuredClone(settingsFixture), providers: settingsFixture.providers.map(({ has_api_key: _hasKey, ...provider }) => ({ ...provider, api_key: "", remove_api_key: false })) });

function Harness({value = initial(),saved=settingsFixture.providers}: {value?: SettingsInput;saved?:Provider[]}) {
  const [draft, setDraft] = useState(() => value);
  latest = draft;
  return <ProviderSettings draft={draft} saved={saved} onChange={setDraft}/>;
}

async function click(selector: string) {
  await act(async () => { host.querySelector<HTMLElement>(selector)!.click(); });
}

beforeEach(async () => {
  vi.resetAllMocks();
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
  host = document.createElement("div"); document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(<Harness/>); });
});
afterEach(async () => { await act(async () => root.unmount()); host.remove(); });

describe("provider model selection", () => {
  it("preserves the search control and current panel scroll while a catalog loads",async()=>{
    const pending=deferred<{id:string;name:string}[]>();
    vi.mocked(api.previewProviderModels).mockReturnValueOnce(pending.promise);
    const panel=host.querySelector<HTMLDivElement>(".provider-details")!;
    const search=host.querySelector<HTMLInputElement>('[aria-label="Search models"]')!;
    let scrollTop=120;
    const restored=vi.fn((value:number)=>{scrollTop=value;});
    Object.defineProperty(panel,"scrollTop",{configurable:true,get:()=>scrollTop,set:restored});
    await click('[aria-label="Refresh models"]');
    expect(restored).toHaveBeenLastCalledWith(120);
    // The user can continue scrolling during the request; do not restore the old position.
    scrollTop=180;
    await act(async()=>pending.resolve(Array.from({length:100},(_,index)=>({id:`model-${index}`,name:`Model ${index}`}))));
    expect(restored).toHaveBeenLastCalledWith(180);
    expect(host.querySelector('[aria-label="Search models"]')).toBe(search);
    expect(host.querySelector<HTMLButtonElement>('[aria-label="Refresh models"]')?.disabled).toBe(false);
  });
  it("selects account models in server order and tests the preferred model without sending conversation content", async () => {
    const provider={...settingsFixture.providers[0],id:"chatgpt-provider",name:"ChatGPT Plan",kind:"chatgpt" as const,models:[],model_names:{},default_model:null,local:false,base_url:"https://api.openai.com/v1"};
    vi.mocked(api.chatgptSession).mockResolvedValue({registered:true,signed_in:true,plan_enabled:true,expired:false,email:"person@example.com",expires_at:null,earliest_refresh_at:null,can_refresh:false,warning:null});
    vi.mocked(api.previewProviderModels).mockResolvedValue([{id:"z-model",name:"Friendly Z"},{id:"a-model",name:"Friendly A"}]);
    vi.mocked(api.chatgptTestConnection).mockResolvedValue({model:"z-model",message:"Connection verified."});
    await act(async()=>{root.unmount();root=createRoot(host);root.render(<Harness value={{...initial(),providers:[{...provider,api_key:"",remove_api_key:false}]}} saved={[provider]}/>)});
    await click('[aria-label="Refresh models"]');
    expect([...host.querySelectorAll(".provider-model-row strong")].map(node=>node.textContent)).toEqual(["Friendly Z","Friendly A"]);
    await click('.provider-model-row input');
    expect(latest.providers[0]).toMatchObject({models:["z-model"],model_names:{"z-model":"Friendly Z"},default_model:"z-model"});
    expect(host.querySelector('[aria-label="Model ID"]')).toBeNull();
    expect(host.querySelector<HTMLButtonElement>('.provider-model-choice button')!.title).toContain("No conversation content is sent");
    expect(host.querySelector('.provider-summary')?.textContent).not.toContain("https://");
    await click('.provider-model-choice button');
    expect(api.chatgptTestConnection).toHaveBeenCalledWith("chatgpt-provider","z-model");
    expect(host.querySelector('.provider-model-choice button')?.textContent).toBe("Passed");
    expect(host.querySelector<HTMLButtonElement>('.provider-model-choice button')!.title).toBe("Connection verified.");
    expect(host.textContent).not.toContain("Connection verified.");
    const pending=deferred<{model:string;message:string}>();
    vi.mocked(api.chatgptTestConnection).mockReturnValueOnce(pending.promise);
    await click('.provider-model-choice button');
    expect(host.querySelector<HTMLButtonElement>('.provider-model-choice button')!.disabled).toBe(true);
    expect(host.querySelector('.provider-model-choice button')?.textContent).toBe("Testing…");
    await act(async()=>pending.reject("Usage limit reached"));
    expect(host.querySelector('.provider-model-choice button')?.textContent).toBe("Failed");
    expect(host.querySelector<HTMLButtonElement>('.provider-model-choice button')!.title).toBe("Usage limit reached");
    await act(async()=>host.querySelectorAll<HTMLInputElement>('.provider-model-row input')[1].click());
    const select=host.querySelector<HTMLSelectElement>('.provider-specific-default select')!;
    await act(async()=>{select.value="a-model";select.dispatchEvent(new Event("change",{bubbles:true}));});
    expect(host.querySelector('.provider-model-choice button')?.textContent).toBe("Test");
    const obsolete=deferred<{model:string;message:string}>();
    vi.mocked(api.chatgptTestConnection).mockReturnValueOnce(obsolete.promise);
    await click('.provider-model-choice button');
    await act(async()=>{select.value="z-model";select.dispatchEvent(new Event("change",{bubbles:true}));});
    await act(async()=>obsolete.resolve({model:"a-model",message:"Old result"}));
    expect(host.querySelector('.provider-model-choice button')?.textContent).toBe("Test");
    await click('.provider-summary button');
    expect(host.querySelector('.provider-editor-body')?.textContent).not.toContain("Base URL");
  });
  it("adds ChatGPT Plan without an API key or premature model selection", async () => {
    await click(".provider-heading button");
    const type=host.querySelector<HTMLSelectElement>(".provider-editor-body select")!;
    await act(async()=>{type.value="chatgpt";type.dispatchEvent(new Event("change",{bubbles:true}))});
    expect(latest.providers.at(-1)).toMatchObject({kind:"chatgpt",api_key:"",remove_api_key:true,models:[],local:false,headers:{}});
    expect(host.querySelector('.provider-editor input[type="password"]')).toBeNull();
    expect(host.querySelector('.provider-editor-body')?.textContent).not.toContain("Base URL");
    await click(".provider-editor footer .primary");
    expect(host.querySelector('[aria-label="ChatGPT account"]')?.textContent).toContain("Save settings first");
    expect(host.querySelector('[aria-label="Model ID"]')).toBeNull();
    expect(api.previewProviderModels).not.toHaveBeenCalled();
  });
  it("loads a large catalog without selecting it, then preserves only chosen models", async () => {
    const catalog = Array.from({ length: 500 }, (_, index) => {
      const id = `vendor/model-${String(index).padStart(3, "0")}`;
      return {id, name: id};
    });
    vi.mocked(api.previewProviderModels).mockResolvedValue(catalog);
    await click('.provider-model-bar button[aria-label="Refresh models"]');
    expect(api.previewProviderModels).toHaveBeenCalledWith(expect.objectContaining({ id: "ollama", models: ["old-model"] }));
    expect(host.querySelectorAll('.provider-model-row input:checked')).toHaveLength(1);
    expect(latest.providers[0].models).toEqual(["old-model"]);
    const search = host.querySelector<HTMLInputElement>('input[aria-label="Search models"]')!;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(search, "model-042");
      search.dispatchEvent(new Event("input", { bubbles: true }));
    });
    expect(host.querySelectorAll(".provider-model-row")).toHaveLength(1);
    const target = [...host.querySelectorAll<HTMLLabelElement>(".provider-model-row")].find(row => row.textContent?.includes("vendor/model-042"))!;
    await act(async () => { target.querySelector("input")!.click(); });
    expect(latest.providers[0].models).toEqual(["old-model", "vendor/model-042"]);
    expect(latest.default_model).toBe("old-model");
    await click('.provider-model-bar button[aria-label="Refresh models"]');
    expect(latest.providers[0].models).toEqual(["old-model", "vendor/model-042"]);
  });

  it("discovers models for a new connection before settings are saved", async () => {
    vi.mocked(api.previewProviderModels).mockResolvedValue([{id: "acme/first", name: "Acme First"}]);
    await click(".provider-heading button");
    const type = host.querySelector<HTMLSelectElement>(".provider-editor-body select")!;
    await act(async () => { type.value = "openrouter"; type.dispatchEvent(new Event("change", { bubbles: true })); });
    expect(latest.providers.at(-1)).toMatchObject({ kind: "openrouter", base_url: "https://openrouter.ai/api/v1" });
    await click(".provider-editor footer .primary");
    await click(".provider-empty button");
    expect(api.previewProviderModels).toHaveBeenCalledWith(expect.objectContaining({ kind: "openrouter" }));
    expect(latest.providers.at(-1)?.models).toEqual([]);
    await act(async () => { host.querySelector<HTMLInputElement>(".provider-model-row input")!.click(); });
    expect(latest.providers.at(-1)?.models).toEqual(["acme/first"]);
    expect(latest.providers.at(-1)?.model_names).toEqual({"acme/first": "Acme First"});
  });

  it("shows OpenRouter names, searches the name and ID, and caches selected names", async () => {
    const openrouter = {
      ...initial().providers[0], id: "router", name: "OpenRouter", kind: "openrouter" as const,
      base_url: "https://openrouter.ai/api/v1", models: ["openai/gpt-4"], default_model: "openai/gpt-4",
    };
    await act(async () => root.render(<Harness key="router" value={{...initial(), providers: [openrouter]}}/>));
    vi.mocked(api.previewProviderModels).mockResolvedValue([
      {id: "openai/gpt-4", name: "GPT-4"},
      {id: "anthropic/claude-3", name: "Claude 3"},
    ]);
    await click('.provider-model-bar button[aria-label="Refresh models"]');
    expect(host.querySelector(".provider-model-list")?.textContent).toContain("GPT-4");
    expect(host.querySelector(".provider-model-list")?.textContent).toContain("openai/gpt-4");
    expect(latest.providers[0].model_names).toEqual({"openai/gpt-4": "GPT-4"});
    const search = host.querySelector<HTMLInputElement>('input[aria-label="Search models"]')!;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(search, "claude-3");
      search.dispatchEvent(new Event("input", {bubbles: true}));
    });
    expect(host.querySelectorAll(".provider-model-row")).toHaveLength(1);
    expect(host.querySelector(".provider-model-row")?.textContent).toContain("Claude 3");
  });

  it("stores a manual context window for a selected model", async () => {
    const field = host.querySelector<HTMLInputElement>('input[aria-label="Context window for old-model"]')!;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(field, "32768");
      field.dispatchEvent(new Event("input", { bubbles: true }));
    });
    expect(latest.providers[0].context_windows).toEqual({"old-model": 32768});
  });
});
