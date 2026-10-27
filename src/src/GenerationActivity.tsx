import { useI18n } from "./i18n";
import type { ToolActivity } from "./api";
import { GenerationIndicator } from "./GenerationIndicator";
import "./generation-activity.css";

const runningLabels: Record<string, string> = {
  search_memory:"Searching memory…",
  read_memory:"Reading memory…",
  write_memory:"Saving memory…",
  delete_memory:"Deleting memory…",
  list_skills: "Discovering skills…",
  load_skill: "Loading skill…",
  read_web_page: "Reading page…",
  read_file: "Reading file…",
  web_search: "Searching the web…",
  search_files: "Searching files…",
  search_conversations: "Searching conversations…",
  run_python: "Running Python…",
  create_article: "Saving article…",
};

export function GenerationActivity({active, tools = [], thinking = false, status = ""}: {
  active: boolean;
  tools?: ToolActivity[];
  thinking?: boolean;
  status?: string;
}) {
  const {t}=useI18n();
  if (!active) return null;
  const running = tools.filter(tool => tool.status === "started");
  const label = status || (running.length === 1 ? runningLabels[running[0].name] || "Running tool…"
    : running.length > 1 ? "Running tools…"
    : thinking ? "Thinking…" : "Generating response…");
  return <div className="generation-activity" role="status" aria-live="polite">
    <GenerationIndicator label={t("Response in progress")}/><span>{t(label)}</span>
  </div>;
}
