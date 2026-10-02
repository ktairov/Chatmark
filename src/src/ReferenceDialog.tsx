import { useState } from "react";
import { X } from "lucide-react";
import { api } from "./api";
import "./reference-dialog.css";

export type ReferenceKind = "web" | "text" | "conversation" | "message" | "file-link";

const labels: Record<ReferenceKind, string> = {
  web: "Web link",
  text: "Pasted text",
  conversation: "Conversation ID",
  message: "Message ID",
  "file-link": "Linked file",
};

export function ReferenceDialog({add,close}:{add:(kind:ReferenceKind,value:string)=>Promise<void>;close:()=>void}) {
  const [kind,setKind]=useState<ReferenceKind>("web");
  const [value,setValue]=useState("");
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const chooseFile=async()=>{
    try { const path=await api.chooseAttachment(); if(path)setValue(path); }
    catch(error) { setError(error instanceof Error?error.message:String(error)); }
  };
  const submit=async()=>{
    const next=value.trim();
    if(!next)return;
    if(kind==="web") {
      try { if(!["http:","https:"].includes(new URL(next).protocol))throw new Error(); }
      catch { setError("Enter an http or https URL."); return; }
    }
    setBusy(true);setError("");
    try { await add(kind,next); close(); }
    catch(error) { setError(error instanceof Error?error.message:String(error)); }
    finally { setBusy(false); }
  };
  return <div className="modal-backdrop" role="presentation" onMouseDown={event=>event.target===event.currentTarget&&!busy&&close()}>
    <section className="path-modal reference-dialog" role="dialog" aria-modal="true" aria-label="Add reference">
      <header><h3>Add reference</h3><button className="icon" type="button" aria-label="Close" onClick={close} disabled={busy}><X/></button></header>
      <form onSubmit={event=>{event.preventDefault();void submit()}}>
        <label className="dialog-field"><span>Type</span><select autoFocus value={kind} onChange={event=>{setKind(event.target.value as ReferenceKind);setValue("");setError("")}} disabled={busy}>{Object.entries(labels).map(([id,label])=><option key={id} value={id}>{label}</option>)}</select></label>
        <label className="dialog-field"><span>{labels[kind]}</span>{kind==="text"?<textarea value={value} onChange={event=>setValue(event.target.value)} placeholder="Paste text here" disabled={busy}/>:<input value={value} onChange={event=>setValue(event.target.value)} placeholder={kind==="web"?"https://…":kind==="file-link"?"Choose a local file":`Enter ${labels[kind].toLowerCase()}`} readOnly={kind==="file-link"} disabled={busy}/>}</label>
        {kind==="file-link"&&<button className="reference-choose-file" type="button" onClick={()=>void chooseFile()} disabled={busy}>Choose file…</button>}
        <p className="reference-note">References are saved with the message. Web pages and other conversations are not opened automatically.</p>
        {error&&<p className="encryption-error" role="alert">{error}</p>}
        <div className="modal-actions"><button type="button" onClick={close} disabled={busy}>Cancel</button><button className="primary" type="submit" disabled={busy||!value.trim()}>{busy?"Adding…":"Add"}</button></div>
      </form>
    </section>
  </div>;
}
