import { useState } from "react";
import { FolderOpen } from "lucide-react";
import { useI18n } from "./i18n";
import "./workspace-recovery.css";

export type UnsavedWorkspaceText = {title: string; content: string; encrypted?: boolean};

export function WorkspaceText({items}: {items: UnsavedWorkspaceText[]}) {
  const {t}=useI18n();
  const [notice,setNotice]=useState("");
  return <div className="workspace-unsaved-text">
    {items.map((item,index)=><label key={index}><strong>{item.title}</strong><textarea readOnly value={item.content}/><button type="button" onClick={()=>void navigator.clipboard.writeText(item.content).then(()=>setNotice(t("Copied"))).catch(()=>setNotice(t("Select the text and copy it manually.")))}>{t("Copy")}</button></label>)}
    {notice&&<p role="status">{notice}</p>}
  </div>;
}

export function WorkspaceRecovery({path,busy,items,retry,open,manage,settings,forget}: {
  path:string; busy:boolean; items:UnsavedWorkspaceText[]; retry:()=>void; open:()=>void; manage:()=>void; settings:()=>void; forget:()=>void;
}) {
  const {t}=useI18n();
  return <section className="workspace-recovery" aria-label={t("Workspace unavailable")}>
    <FolderOpen size={30}/><h1>{path?t("Workspace unavailable"):t("No workspace selected")}</h1>
    {path&&<><code>{path}</code><p>{t("The folder may have been moved, removed or be on a disconnected drive.")}</p></>}
    <div className="workspace-recovery-actions">
      {path&&<button className="primary" disabled={busy} onClick={retry}>{t("Retry")}</button>}
      <button disabled={busy} onClick={open}>{t("Open Existing…")}</button>
      <button disabled={busy} onClick={manage}>{t("Workspaces")}</button>
      <button disabled={busy} onClick={settings}>{t("Settings")}</button>
      {path&&<button disabled={busy} onClick={forget}>{t("Remove from list")}</button>}
    </div>
    {!!items.length&&<><p>{t("Unsaved text is kept in memory. Copy it before closing the application.")}</p><WorkspaceText items={items}/></>}
  </section>;
}
