import { Check, CircleAlert, FileText, Globe2, LoaderCircle, Search, X } from "lucide-react";
import type { ToolActivity } from "./api";
import "./tool-activity.css";

export function ToolActivityList({items}:{items:ToolActivity[]}) {
  if (!items.length) return null;
  return <div className="tool-activity-panel" aria-label="Tool activity" aria-live="polite">
    <span className="tool-activity-heading">Tool activity</span>
    <div className="tool-activity-list">{items.map(item => <div className="tool-activity-row" key={item.call_id} title={`${item.name}: ${item.target} (${item.status})`}>
      {item.name === "web_search" || item.name === "read_web_page" ? <Globe2/> : item.name === "search_files" ? <Search/> : <FileText/>}
      <span className="tool-activity-name">{item.name.replaceAll("_", " ")}</span>
      <span className="tool-activity-target" title={item.target}>{item.target}</span>
      {item.status === "started" ? <LoaderCircle className="tool-activity-spinner" aria-label="Running"/> : item.status === "failed" ? <CircleAlert aria-label="Failed"/> : item.status === "stopped" ? <X aria-label="Stopped"/> : <Check aria-label="Completed"/>}
    </div>)}</div>
  </div>;
}
