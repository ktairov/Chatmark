import { createRoot } from "react-dom/client";
import { App } from "../src/App";
import { SettingsDialog } from "../src/SettingsDialog";
import { TaskDialog, TaskList } from "../src/ScheduledTasks";
import { MessageCard } from "../src/ConversationMessage";
import { api, events, type ScheduledTask, type TaskView } from "../src/api";
import { conversationFixture, settingsFixture } from "../src/test/fixtures";
import "../src/theme.css";
import "../src/styles.css";
import "../src/theme-controls.css";

// Only the native boundary is stubbed: components and the production CSS are real.
const noop = () => {};
const chat = conversationFixture("layout", "Layout conversation");
for (const key of Object.keys(events)) Object.assign(events, { [key]: async () => noop });
Object.assign(api, {
  updateMenu: async () => {}, settings: async () => settingsFixture,
  list: async () => [chat], load: async () => chat, folders: async () => [],
  skills: async () => [], defaultSkills: async () => [], tasks: async () => [],
  refreshOllamaModels: async () => [], workspaceStatus: async () => true,
  modelContext: async () => ({ allocated_context: null, model_limit: null }),
  modelThinkingOptions: async () => ({ modes: ["auto", "off"], status: "verified" }),
  chatgptSession: async () => ({ registered: true, signed_in: true, email: "layout@example.com", plan_enabled: true, can_refresh: true }),
});

const task: ScheduledTask = {
  id: "task", name: "A task", conversation_id: chat.id, prompt: "Research the topic",
  provider_id: "ollama", model: "old-model", thinking_mode: "auto", skill_ids: [],
  files_enabled: true, web_enabled: true, enabled: false,
  schedule: { frequency: "daily", time: "09:00", days: [] }, created_at: "", updated_at: "",
};
const view = new URLSearchParams(location.search).get("view");
if(view === "workspace-missing") {
  Object.assign(api, {workspaceStatus:async()=>false, settings:async()=>({...settingsFixture,workspace_root:"/Volumes/Disconnected Drive/Research/Chatmark"})});
}
if(view === "articles") {
  const source={...chat,messages:[{...chat.messages[0],id:"article-response",role:"assistant" as const,content:"The article is ready."}]};
  const article={...chat,id:"generated-article",title:"An article with detailed findings, examples and references",folder:"Articles/Research",article_source:{conversation_id:chat.id,message_id:"article-response"}};
  Object.assign(api,{list:async()=>[source,article],load:async(id:string)=>id===article.id?article:source,chooseExportFolder:async()=>"/exports",exportArticle:async()=>"/exports/findings.md"});
}
if(view === "composerkeys") {
  let stored=chat;
  const submissions:string[]=[];
  Object.assign(window,{composerSubmissions:submissions});
  Object.assign(api,{
    save:async(value:typeof chat)=>{stored=value;return stored;},
    append:async(_id:string,input:Parameters<typeof api.append>[1])=>{
      submissions.push(input.content);
      stored={...stored,messages:[...stored.messages,{...stored.messages[0],id:"sent",content:input.content,role:"user"}]};
      return stored;
    },
    generate:async()=>stored,
  });
}
let element;
if (view === "tasks") {
  const tasks: TaskView[] = ["Short", "A long task title that wraps over several lines without shrinking its status icon"].map((name, index) => ({
    ...task, id: String(index), name, scheduler_registered: true, next_run: null, last_run: null,
  }));
  element = <><aside className="sidebar" style={{ width: 290 }}><TaskList tasks={tasks} activeId="" onSelect={noop} onEdit={noop} onChange={noop} onError={noop}/></aside>
    <TaskDialog initial={task} settings={settingsFixture} onSaved={noop} onClose={noop}/></>;
} else if (view === "keybindings") {
  element = <SettingsDialog value={settingsFixture} availableModels={{}} preview={noop} save={noop} close={noop} manageWorkspaces={noop} onSkillsChanged={noop}/>;
} else if (view === "providers") {
  const provider = { ...settingsFixture.providers[0], id: "chatgpt", name: "ChatGPT Plan", kind: "chatgpt" as const, models: ["layout-model"], default_model: "layout-model" };
  Object.assign(api, { previewProviderModels: () => new Promise(resolve => {
    Object.assign(window, { releaseCatalog: (count = 80) => resolve(Array.from({ length: count }, (_, index) => ({ id: `model-${index}`, name: `Model ${index}` }))) });
  }) });
  element = <SettingsDialog value={{ ...settingsFixture, providers: [provider] }} availableModels={{chatgpt:Array.from({length:40},(_,i)=>`old-${i}`)}} preview={noop} save={noop} close={noop} manageWorkspaces={noop} onSkillsChanged={noop}/>;
} else if (view === "activity") {
  element = <main className="conversation-pane"><div className="messages"><MessageCard message={{...chat.messages[0],role:"assistant",content:"Partial response",tokens_per_second:19.8}} streaming onEdit={noop} onDelete={noop} onFork={noop}/></div></main>;
} else element = <App/>;
createRoot(document.getElementById("root")!).render(element);
