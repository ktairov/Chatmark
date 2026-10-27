import { useI18n } from "./i18n";
import { Globe2 } from "lucide-react";

export function ToolsToggle({enabled,hasSearchKey,disabled,onChange}:{
  enabled:boolean;hasSearchKey:boolean;disabled:boolean;onChange:(enabled:boolean)=>void;
}) {
  const {t}=useI18n();
  const description="Workspace files, Python, and public web pages"+(hasSearchKey?", including web search":"; add a Brave key in Settings for web search");
  return <button type="button" className={`attach-button composer-tools-button ${enabled?"active":""}`} aria-label={t("Tools")} aria-pressed={enabled} title={t("{value0} all tools · {value1}",{value0:enabled ? t("Disable") : t("Enable"),value1:description})} disabled={disabled} onClick={()=>onChange(!enabled)}><Globe2/></button>;
}
