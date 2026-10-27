import { useI18n } from "./i18n";
import { BookOpen, Brain, Check, CircleAlert, Clock3, Code2, FileText, Globe2, Pencil, Search, Trash2, Wrench, X } from "lucide-react";
import type { ToolActivity } from "./api";
import { GenerationIndicator } from "./GenerationIndicator";
import "./tool-activity.css";

const toolLabels:Record<string,string>={
  search_memory:"Search memory",
  read_memory:"Read memory",
  write_memory:"Save memory",
  delete_memory:"Delete memory",
  list_skills:"List skills",
  load_skill:"Load skill",
  get_current_datetime:"Current date and time",
  list_files:"List files",
  read_file:"Read file",
  search_files:"Search files",
  search_conversations:"Search conversations",
  web_search:"Web search",
  read_web_page:"Read page",
  write_file:"Write file",
  create_article:"Create article",
  delete_file:"Delete file",
  run_python:"Run Python",
};

export function ToolActivityList({items,active=false}:{items:ToolActivity[];active?:boolean}) {
  const {t}=useI18n();
  if (!items.length) return null;
  const running=active&&items.some(item=>item.status==="started");
  return <details className="tool-activity-panel" aria-label={t("Tool activity")} open={active}>
    <summary><Wrench/><span>{t("Tools")}</span><span className="tool-activity-count">{items.length}</span>{running && <GenerationIndicator label={t("Running tool")}/>}</summary>
    <div className="tool-activity-list" aria-live="polite">{items.map(item => <details className="tool-activity-item" key={item.call_id}>
      <summary className="tool-activity-row" title={`${item.name}: ${item.target} (${item.status})`}>
        {item.name.endsWith("_memory") ? <Brain/> : item.name === "list_skills" || item.name === "load_skill" ? <BookOpen/> : item.name === "get_current_datetime" ? <Clock3/> : item.name === "run_python" ? <Code2/> : item.name === "web_search" || item.name === "read_web_page" ? <Globe2/> : item.name === "search_files" || item.name === "search_conversations" ? <Search/> : item.name === "write_file" ? <Pencil/> : item.name === "delete_file" ? <Trash2/> : <FileText/>}
        {item.status === "started" ? <GenerationIndicator label={t("Running tool")}/> : item.status === "failed" ? <CircleAlert aria-label={t("Failed")}/> : item.status === "stopped" ? <X aria-label={t("Stopped")}/> : <Check aria-label={t("Completed")}/>}
        <span className="tool-activity-name">{t(toolLabels[item.name] || item.name.replaceAll("_", " "))}</span>
        <span className="tool-activity-target" title={item.target}>{item.target}</span>
      </summary>
      <div className="tool-activity-details">
        {Object.entries(item.arguments||{}).map(([key,value])=><div key={key}><span>{key.replaceAll("_", " ")}</span><code>{String(value)}</code></div>)}
        {item.summary && <p>{item.summary}</p>}
        {item.error && <p className="tool-activity-error">{item.error}</p>}
        {!item.summary&&!item.error&&item.status==="started" && <p>{t("Running…")}</p>}
      </div>
    </details>)}</div>
  </details>;
}
