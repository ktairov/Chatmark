// @vitest-environment jsdom
import { host, root, recreateRoot, first, mount } from "./test/appHarness";
import { act } from "react";
import { describe, expect, it, vi } from "vitest";
import { api, type ModelCatalog } from "./api";
import { deferred, settingsFixture } from "./test/fixtures";

describe("application providers", () => {
  it("shows a saved model name while keeping its OpenRouter ID for selection", async () => {
    const model = "openai/gpt-4";
    const chat = {...first, default_provider: "router", default_model: model};
    vi.mocked(api.settings).mockResolvedValue({
      ...settingsFixture,
      default_provider: "router",
      default_model: model,
      providers: [{...settingsFixture.providers[0], id: "router", name: "OpenRouter", kind: "openrouter", models: [model], model_names: {[model]: "GPT-4"}}],
    });
    vi.mocked(api.list).mockResolvedValue([chat]);
    vi.mocked(api.load).mockResolvedValue(chat);
    await mount();
    const picker = host.querySelector<HTMLButtonElement>(".model-picker")!;
    expect(picker.textContent).toContain("GPT-4");
    expect(picker.title).not.toContain(model);
    await act(async () => picker.click());
    const option = host.querySelector<HTMLButtonElement>('.model-picker-option[role="option"]')!;
    expect(option.textContent).toContain("GPT-4");
    expect(option.textContent).not.toContain(model);
    expect(option.querySelector("small")).toBeNull();
  });

  it("shows a model ID only when no human-readable name is available", async () => {
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('.composer button[aria-label="Provider and model"]')!.click());
    const option = host.querySelector<HTMLButtonElement>('.composer .model-picker-option[role="option"]')!;
    expect(option.textContent).toContain("old-model");
  });

  it("disables thinking for an Ollama model without the capability", async () => {
    const withThinking = {...first, thinking_mode: "medium"};
    vi.mocked(api.load).mockResolvedValue(withThinking);
    vi.mocked(api.modelThinkingOptions).mockResolvedValue({modes:["auto"],status:"verified"});
    await mount();
    const picker = host.querySelector<HTMLButtonElement>('button[aria-label="Thinking mode"]')!;
    expect(picker.disabled).toBe(true);
    expect(picker.textContent).toContain("Auto");
    expect(host.querySelector(".thinking-picker-popover")).toBeNull();
    expect(api.modelThinkingOptions).toHaveBeenCalledWith("ollama", "old-model");
  });

  it("does not offer Off when a model requires thinking", async () => {
    vi.mocked(api.modelThinkingOptions).mockResolvedValue({modes:["auto","low","medium","high"],status:"verified"});
    await mount();
    const picker=host.querySelector<HTMLButtonElement>('button[aria-label="Thinking mode"]')!;
    expect(picker.textContent).toContain("Auto");
    await act(async()=>picker.click());
    const modes=[...host.querySelectorAll<HTMLElement>('.thinking-picker-popover [role="option"]')].map(item=>item.textContent);
    expect(modes).toEqual(["Auto","Low","Medium","High"]);
    expect(modes).not.toContain("Off");
  });

  it("falls back to Auto when an OpenAI model is absent from the local registry", async () => {
    const unknown={...first,default_provider:"openai",default_model:"new-openai-model",thinking_mode:"off"};
    vi.mocked(api.settings).mockResolvedValue({...settingsFixture,providers:[...settingsFixture.providers,{
      ...settingsFixture.providers[0],id:"openai",name:"OpenAI",kind:"openai",local:false,models:["new-openai-model"],default_model:"new-openai-model",
    }]});
    vi.mocked(api.load).mockResolvedValue(unknown);
    vi.mocked(api.modelThinkingOptions).mockResolvedValue({modes:["auto"],status:"unknown"});
    await mount();
    expect(api.modelThinkingOptions).toHaveBeenCalledWith("openai","new-openai-model");
    const picker=host.querySelector<HTMLButtonElement>('button[aria-label="Thinking mode"]')!;
    expect(picker.disabled).toBe(true);
    expect(picker.textContent).toContain("Auto");
    expect(picker.title).toContain("unknown");
  });

  it("preserves a selected thinking mode when capability discovery fails", async () => {
    vi.mocked(api.modelThinkingOptions).mockRejectedValue(new Error("offline"));
    await mount();
    const picker=host.querySelector<HTMLButtonElement>('button[aria-label="Thinking mode"]')!;
    expect(picker.textContent).toContain("Off");
    expect(picker.title).toContain("Could not check");
    expect(picker.disabled).toBe(false);
    await act(async()=>picker.click());
    await act(async()=>host.querySelector<HTMLButtonElement>('.thinking-picker-popover [role="option"]')!.click());
    expect(picker.textContent).toContain("Auto");
  });

  it("rechecks thinking after saving connection settings even when its URL is unchanged", async () => {
    vi.mocked(api.saveSettings).mockResolvedValue(structuredClone(settingsFixture));
    await mount();
    expect(api.modelThinkingOptions).toHaveBeenCalledTimes(1);
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Settings"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.modal-footer button')].find(button=>button.textContent==="Save settings")!.click());
    expect(api.modelThinkingOptions).toHaveBeenCalledTimes(2);
  });

  it("opens Thinking above the composer and changes the mode", async () => {
    await mount();
    const picker = host.querySelector<HTMLButtonElement>('button[aria-label="Thinking mode"]')!;
    await act(async () => picker.click());
    expect(picker.getAttribute("aria-expanded")).toBe("true");
    const menu = host.querySelector(".thinking-picker-popover")!;
    expect(menu.querySelectorAll('[role="option"]')).toHaveLength(5);
    await act(async () => [...menu.querySelectorAll<HTMLButtonElement>('[role="option"]')].find(option => option.textContent === "Medium")!.click());
    expect(picker.textContent).toContain("Medium");
    expect(host.querySelector(".thinking-picker-popover")).toBeNull();
    await act(async () => picker.click());
    await act(async () => picker.dispatchEvent(new KeyboardEvent("keydown", {key:"Escape", bubbles:true})));
    expect(host.querySelector(".thinking-picker-popover")).toBeNull();
  });

  it("shows saved chats while Ollama discovery is still pending", async () => {
    const discovery = deferred<ModelCatalog[]>();
    vi.mocked(api.refreshOllamaModels).mockReturnValue(discovery.promise);
    vi.mocked(api.providerModels).mockReturnValue(
      discovery.promise.then((catalogs) => catalogs[0]?.models || []),
    );
    await mount();
    expect(host.querySelector(".markdown")?.textContent).toContain(
      "Body of First conversation",
    );
    expect(api.saveSettings).not.toHaveBeenCalled();
    await act(async () =>
      discovery.resolve([{ provider_id: "ollama", models: ["new-model"] }]),
    );
    await act(async () => host.querySelector<HTMLButtonElement>(".model-picker")!.click());
    expect(host.querySelector(".model-picker-popover")?.textContent).not.toContain("new-model");
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Settings"]')!.click());
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button => button.textContent === "Providers")!.click());
    expect(host.querySelector(".provider-model-list")?.textContent).toContain("new-model");
    expect(api.saveSettings).not.toHaveBeenCalled();
  });

  it("opens the model menu on the first click and closes it with Escape", async () => {
    await mount();
    const picker = host.querySelector<HTMLButtonElement>(".model-picker")!;
    await act(async () => picker.click());
    expect(picker.getAttribute("aria-expanded")).toBe("true");
    expect(host.querySelector(".model-picker-popover")?.textContent).toContain("Ollama");
    await act(async () => picker.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
    expect(host.querySelector(".model-picker-popover")).toBeNull();
  });

  it("selects a model from the provider group in the upward menu", async () => {
    vi.mocked(api.settings).mockResolvedValue({
      ...settingsFixture,
      providers: [{...settingsFixture.providers[0], models: ["old-model", "new-model"]}],
    });
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>(".model-picker")!.click());
    const selectedOption = host.querySelector<HTMLButtonElement>('.model-picker-option[aria-selected="true"]')!;
    expect(selectedOption.firstElementChild?.classList.contains("model-picker-check")).toBe(true);
    expect(selectedOption.querySelector(".model-picker-check svg")).toBeTruthy();
    expect(selectedOption.querySelector(".model-picker-name")?.textContent).toBe("old-model");
    const option = [...host.querySelectorAll<HTMLButtonElement>('.model-picker-option[role="option"]')]
      .find(item => item.textContent?.includes("new-model"))!;
    await act(async () => option.click());
    expect(host.querySelector(".model-picker")?.textContent).toContain("new-model");
    expect(host.querySelector(".model-picker-popover")).toBeNull();
  });

  it("restores each model's thinking mode after switching and restarting", async () => {
    vi.mocked(api.settings).mockResolvedValue({
      ...settingsFixture,
      providers: [{...settingsFixture.providers[0], models: ["old-model", "new-model"]}],
    });
    await mount();
    const chooseMode=async(label:string)=>{
      await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Thinking mode"]')!.click());
      await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.thinking-picker-popover [role="option"]')].find(option=>option.textContent===label)!.click());
    };
    const chooseModel=async(label:string)=>{
      await act(async()=>host.querySelector<HTMLButtonElement>('.composer .model-picker')!.click());
      await act(async()=>[...host.querySelectorAll<HTMLButtonElement>('.composer .model-picker-option[role="option"]')].find(option=>option.textContent?.includes(label))!.click());
    };
    await chooseMode("Low");
    await chooseModel("new-model");
    expect(host.querySelector('[aria-label="Thinking mode"]')?.textContent).toContain("Auto");
    await chooseMode("High");
    await chooseModel("old-model");
    expect(host.querySelector('[aria-label="Thinking mode"]')?.textContent).toContain("Low");
    await act(async()=>root.unmount());
    recreateRoot();
    await mount();
    expect(host.querySelector('[aria-label="Thinking mode"]')?.textContent).toContain("Low");
    await chooseModel("new-model");
    expect(host.querySelector('[aria-label="Thinking mode"]')?.textContent).toContain("High");
    await act(async()=>host.querySelector<HTMLButtonElement>('[aria-label="New conversation"]')!.click());
    expect(host.querySelector('[aria-label="Thinking mode"]')?.textContent).toContain("Low");
  });

  it("clears a saved mode when the model confirms it is unsupported", async () => {
    localStorage.setItem("chatmark-model-thinking-modes-v1", JSON.stringify({[JSON.stringify(["ollama", "old-model"])]:"high"}));
    vi.mocked(api.modelThinkingOptions).mockResolvedValue({modes:["auto","off"],status:"verified"});
    await mount();
    expect(host.querySelector('[aria-label="Thinking mode"]')?.textContent).toContain("Auto");
    const saved=JSON.parse(localStorage.getItem("chatmark-model-thinking-modes-v1")!);
    expect(saved[JSON.stringify(["ollama", "old-model"])]).toBe("auto");
  });

  it("pins a model as the default for new conversations and can unpin it", async () => {
    vi.mocked(api.settings).mockResolvedValue({
      ...settingsFixture,
      default_provider: null,
      default_model: null,
    });
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>(".model-picker")!.click());
    expect([...host.querySelectorAll('[role="option"]')].some(item => item.textContent === "Choose model")).toBe(false);
    await act(async () => host.querySelector<HTMLButtonElement>('.model-picker-default[aria-pressed="false"]')!.click());
    expect(api.setDefaultModel).toHaveBeenCalledWith("ollama", "old-model", true);
    expect(host.querySelector('.model-picker-default[aria-pressed="true"]')).not.toBeNull();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="New conversation"]')!.click());
    expect(api.create).not.toHaveBeenCalled();
    expect(host.querySelector(".model-picker")?.textContent).toContain("old-model");
    await act(async () => host.querySelector<HTMLButtonElement>('.model-picker-default[aria-pressed="true"]')!.click());
    expect(api.setDefaultModel).toHaveBeenLastCalledWith("ollama", "old-model", false);
  });

  it("shows Reset appearance only in the Appearance section", async () => {
    await mount();
    await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="Settings"]')!.click());
    expect(host.querySelector<HTMLButtonElement>(".appearance-reset button")).toBeNull();
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button => button.textContent === "Appearance")!.click());
    expect(host.querySelector<HTMLButtonElement>(".appearance-reset button")?.textContent).toBe("Reset appearance");
    expect(host.querySelector(".modal-footer")?.textContent).not.toContain("Reset appearance");
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button => button.textContent === "Providers")!.click());
    expect(host.querySelector<HTMLButtonElement>(".appearance-reset button")).toBeNull();
  });

  it("shows installed skills read-only and opens their folder in Finder", async () => {
    vi.mocked(api.skills).mockResolvedValue([{id:"conversation-to-article",name:"Conversation Article",description:"Write an article",content:"---\nname: Conversation Article\ndescription: Write an article\n---\nWrite Markdown."}]);
    vi.mocked(api.openSkillsFolder).mockResolvedValue();
    await mount();
    await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Settings"]')!.click());
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button=>button.textContent==="Skills")!.click());
    expect(host.querySelectorAll(".skill-settings-header-actions .settings-header-action")).toHaveLength(2);
    expect(host.querySelector(".skill-settings-list")?.textContent).toContain("Conversation Article");
    await act(async()=>host.querySelector<HTMLButtonElement>(".skill-settings-row > button")!.click());
    expect(host.querySelector(".skill-settings-preview")?.textContent).toContain("Folder ID: conversation-to-article");
    expect(host.querySelector(".skill-settings-preview pre")?.textContent).toContain("Write Markdown.");
    expect(host.querySelector(".skill-settings-layout textarea")).toBeNull();
    expect(host.querySelector(".settings-title")?.textContent).not.toContain("New skill");
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".skill-settings-header-actions button")].find(button=>button.textContent==="Open in Finder")!.click());
    expect(api.openSkillsFolder).toHaveBeenCalledOnce();
    await act(async()=>[...host.querySelectorAll<HTMLButtonElement>(".settings-nav button")].find(button=>button.textContent==="Compact")!.click());
    expect(host.querySelector<HTMLButtonElement>(".settings-title .settings-header-action")?.textContent).toBe("Restore default");
  });
});
