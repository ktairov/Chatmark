import { Globe2 } from "lucide-react";

export function ToolsToggle({enabled,hasSearchKey,disabled,onChange}:{
  enabled:boolean;hasSearchKey:boolean;disabled:boolean;onChange:(enabled:boolean)=>void;
}) {
  const description="Workspace files, Python, and public web pages"+(hasSearchKey?", including web search":"; add a Brave key in Settings for web search");
  return <button type="button" className={`attach-button composer-tools-button ${enabled?"active":""}`} aria-label="Tools" aria-pressed={enabled} title={`${enabled?"Disable":"Enable"} all tools · ${description}`} disabled={disabled} onClick={()=>onChange(!enabled)}><Globe2/></button>;
}
