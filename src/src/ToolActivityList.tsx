import { Check, CircleAlert, Clock3, FileText, Globe2, LoaderCircle, Search, Wrench, X } from "lucide-react";
import type { ToolActivity } from "./api";
import "./tool-activity.css";

const toolLabels:Record<string,string>={
  get_current_datetime:"Current date and time",
  list_files:"List files",
  read_file:"Read file",
  search_files:"Search files",
  search_conversations:"Search conversations",
  web_search:"Web search",
  read_web_page:"Read page",
};

export function ToolActivityList({items,active=false}:{items:ToolActivity[];active?:boolean}) {
  if (!items.length) return null;
  const running=active&&items.some(item=>item.status==="started");
  return <details className="tool-activity-panel" aria-label="Tool activity" open={active}>
    <summary><Wrench/><span>Tools</span><span className="tool-activity-count">{items.length}</span>{running&&<LoaderCircle className="tool-activity-spinner" aria-label="Running"/>}</summary>
    <div className="tool-activity-list" aria-live="polite">{items.map(item => <div className="tool-activity-row" key={item.call_id} title={`${item.name}: ${item.target} (${item.status})`}>
      {item.name === "get_current_datetime" ? <Clock3/> : item.name === "web_search" || item.name === "read_web_page" ? <Globe2/> : item.name === "search_files" || item.name === "search_conversations" ? <Search/> : <FileText/>}
      <span className="tool-activity-name">{toolLabels[item.name]||item.name.replaceAll("_", " ")}</span>
      <span className="tool-activity-target" title={item.target}>{item.target}</span>
      {item.status === "started" ? <LoaderCircle className="tool-activity-spinner" aria-label="Running"/> : item.status === "failed" ? <CircleAlert aria-label="Failed"/> : item.status === "stopped" ? <X aria-label="Stopped"/> : <Check aria-label="Completed"/>}
    </div>)}</div>
  </details>;
}
