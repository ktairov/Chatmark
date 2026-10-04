import { useEffect, useState, type ReactNode } from "react";
import { X } from "lucide-react";
import { api } from "./api";
import { errorMessage, type AppSettings, type FolderEntry } from "./model";

export type SidebarForm={operation:"rename-folder"|"rename-conversation"|"move-conversation";path:string;value:string};

export function Modal({title,children,close,wide=false}:{title:string;children:ReactNode;close:()=>void;wide?:boolean}){
  return <div className="modal-backdrop" onMouseDown={event=>event.target===event.currentTarget&&close()}><section className={`modal ${wide?"settings-modal":""}`}><header><h2>{title}</h2><button className="icon" onClick={close}><X/></button></header>{children}</section></div>;
}

export function NewFolderDialog({parent,busy,submit,close}:{parent:string;busy:boolean;submit:(name:string)=>void;close:()=>void}){
  const [name,setName]=useState("");
  useEffect(()=>{const keydown=(event:KeyboardEvent)=>{if(event.key==="Escape"&&!busy)close()};window.addEventListener("keydown",keydown);return()=>window.removeEventListener("keydown",keydown)},[busy,close]);
  return <div className="modal-backdrop" role="presentation" onMouseDown={event=>event.target===event.currentTarget&&close()}>
    <section className="path-modal" role="dialog" aria-modal="true" aria-label="New folder">
      <h3>New folder</h3><form onSubmit={event=>{event.preventDefault();if(name.trim())submit(name.trim())}}>
        <label className="dialog-field"><span>Name</span><input autoFocus value={name} onChange={event=>setName(event.target.value)} disabled={busy}/></label>
        {parent&&<p className="dialog-location">Inside {parent}</p>}
        <div className="modal-actions"><button type="button" onClick={close} disabled={busy}>Cancel</button><button className="primary" type="submit" disabled={busy||!name.trim()}>{busy?"Creating…":"Confirm"}</button></div>
      </form>
    </section>
  </div>;
}

export function WorkspaceDialog({settings,busy,create,openWorkspace,forget,show,close}:{settings:AppSettings;busy:boolean;create:(parent:string,name:string)=>Promise<void>;openWorkspace:(path:string)=>Promise<void>;forget:(path:string)=>Promise<void>;show:(path:string)=>Promise<void>;close:()=>void}){
  const [mode,setMode]=useState<"list"|"create">("list");
  const [parent,setParent]=useState("");const [name,setName]=useState("");
  const [availability,setAvailability]=useState<Record<string,boolean>>({});
  useEffect(()=>{let active=true;void Promise.all(settings.workspace_roots.map(async path=>[path,await api.workspaceStatus(path).catch(()=>false)] as const)).then(results=>{if(active)setAvailability(Object.fromEntries(results))});return()=>{active=false}},[settings.workspace_roots]);
  return <Modal title="Workspaces" close={close}><div className="settings-body workspace-manager">
    {mode==="create"?<><p>Create a new Chatmark folder inside an existing location.</p><label className="dialog-field"><span>Location</span><div className="path-field"><input value={parent} onChange={event=>setParent(event.target.value)} placeholder="Choose a parent folder"/><button onClick={async()=>{const path=await api.chooseWorkspace(undefined,"Choose parent folder");if(path)setParent(path)}}>Choose</button></div></label><label className="dialog-field"><span>Workspace name</span><input value={name} onChange={event=>setName(event.target.value)}/></label></>:<><p>Removing a workspace from this list does not delete its files.</p>{settings.workspace_roots.map(path=><div className="workspace-manager-row" key={path}><div><strong>{path.split("/").pop()||path}{path===settings.workspace_root?" · Current":""}{availability[path]===false&&<span className="workspace-unavailable"> · Unavailable</span>}</strong><small title={path}>{path}</small></div><button disabled={busy||path===settings.workspace_root||availability[path]===false} onClick={()=>void openWorkspace(path)}>Open</button><button disabled={busy||availability[path]===false} onClick={()=>void show(path)}>Show in Finder</button><button disabled={busy||path===settings.workspace_root} onClick={()=>void forget(path)}>Remove</button></div>)}</>}
  </div><footer className="modal-footer">{mode==="create"?<><button onClick={()=>setMode("list")}>Back</button><button className="primary" disabled={busy||!parent.trim()||!name.trim()} onClick={()=>void create(parent,name)}>{busy?"Creating…":"Create Workspace"}</button></>:<><button onClick={()=>setMode("create")}>Create Workspace…</button><button onClick={()=>void openWorkspace("")}>Open Existing…</button><button onClick={close}>Done</button></>}</footer></Modal>;
}

export function ConversationPasswordDialog({mode,submit,close}:{mode:"encrypt"|"unlock";submit:(password:string)=>Promise<void>;close:()=>void}){
  const [password,setPassword]=useState("");
  const [confirmation,setConfirmation]=useState("");
  const [submitting,setSubmitting]=useState(false);
  const [error,setError]=useState("");
  useEffect(()=>{const keydown=(event:KeyboardEvent)=>{if(event.key==="Escape"&&!submitting)close()};window.addEventListener("keydown",keydown);return()=>window.removeEventListener("keydown",keydown)},[submitting,close]);
  const confirm=async()=>{
    if(!password){setError("Enter a password.");return}
    if(mode==="encrypt"&&password!==confirmation){setError("Passwords do not match.");return}
    setError("");setSubmitting(true);
    try{await submit(password)}catch(e){setError(errorMessage(e))}finally{setSubmitting(false)}
  };
  const encrypting=mode==="encrypt";
  const title=encrypting?"Encrypt conversation":"Unlock conversation";
  return <div className="modal-backdrop" role="presentation" onMouseDown={event=>event.target===event.currentTarget&&!submitting&&close()}><section className="path-modal encryption-dialog" role="dialog" aria-modal="true" aria-label={title}><h3>{title}</h3><p>{encrypting?"The conversation and its copied attachments will be encrypted on disk. Keep this password safe; Chatmark cannot recover it.":"Enter the conversation password to read its messages."}</p><form onSubmit={event=>{event.preventDefault();void confirm()}}><label className="dialog-field"><span>Password</span><input autoFocus type="password" autoComplete={encrypting?"new-password":"current-password"} value={password} onChange={event=>setPassword(event.target.value)} disabled={submitting}/></label>{encrypting&&<label className="dialog-field"><span>Confirm password</span><input type="password" autoComplete="new-password" value={confirmation} onChange={event=>setConfirmation(event.target.value)} disabled={submitting}/></label>}{error&&<p className="encryption-error" role="alert">{error}</p>}<div className="modal-actions"><button type="button" onClick={close} disabled={submitting}>Cancel</button><button className="primary" type="submit" disabled={submitting||!password||(encrypting&&!confirmation)}>{submitting?(encrypting?"Encrypting…":"Unlocking…"):(encrypting?"Encrypt":"Unlock")}</button></div></form></section></div>;
}

export function EncryptedBranchDialog({submit,close}:{submit:(encrypted:boolean,password:string|null)=>Promise<void>;close:()=>void}){
  const [encrypted,setEncrypted]=useState(true);
  const [password,setPassword]=useState("");
  const [confirmation,setConfirmation]=useState("");
  const [submitting,setSubmitting]=useState(false);
  const [error,setError]=useState("");
  useEffect(()=>{const keydown=(event:KeyboardEvent)=>{if(event.key==="Escape"&&!submitting)close()};window.addEventListener("keydown",keydown);return()=>window.removeEventListener("keydown",keydown)},[submitting,close]);
  const confirm=async()=>{
    if(encrypted&&!password){setError("Enter a password for the new branch.");return}
    if(encrypted&&password!==confirmation){setError("Passwords do not match.");return}
    setError("");setSubmitting(true);
    try{await submit(encrypted,encrypted?password:null)}catch(e){setError(errorMessage(e))}finally{setSubmitting(false)}
  };
  const title="Create branch";
  return <div className="modal-backdrop" role="presentation" onMouseDown={event=>event.target===event.currentTarget&&!submitting&&close()}><section className="path-modal encryption-dialog branch-dialog" role="dialog" aria-modal="true" aria-label={title}><h3>{title}</h3><p>The source conversation is encrypted. Choose how to store the new branch.</p><form onSubmit={event=>{event.preventDefault();void confirm()}}><label className="branch-encryption-choice"><input type="checkbox" checked={encrypted} onChange={event=>setEncrypted(event.target.checked)} disabled={submitting}/><span>Encrypt the new branch</span></label>{encrypted?<><p className="branch-dialog-note">The branch needs its own password. It can differ from the source password.</p><p className="branch-dialog-warning">The branch title will include text from the selected message and remain readable on disk.</p><label className="dialog-field"><span>New branch password</span><input autoFocus type="password" autoComplete="new-password" value={password} onChange={event=>setPassword(event.target.value)} disabled={submitting}/></label><label className="dialog-field"><span>Confirm password</span><input type="password" autoComplete="new-password" value={confirmation} onChange={event=>setConfirmation(event.target.value)} disabled={submitting}/></label></>:<p className="branch-dialog-warning">This branch and its copied messages and attachments will be readable on disk.</p>}{error&&<p className="encryption-error" role="alert">{error}</p>}<div className="modal-actions"><button type="button" onClick={close} disabled={submitting}>Cancel</button><button className="primary" type="submit" disabled={submitting||(encrypted&&(!password||!confirmation))}>{submitting?"Creating…":"Create branch"}</button></div></form></section></div>;
}

export function SidebarFormDialog({state,folders,busy,submit,close}:{state:SidebarForm;folders:FolderEntry[];busy:boolean;submit:(value:string)=>void;close:()=>void}){
  const [value,setValue]=useState(state.value);
  const moving=state.operation==="move-conversation";
  const title=state.operation==="rename-folder"?"Rename folder":state.operation==="rename-conversation"?"Rename conversation":"Move to folder";
  useEffect(()=>{const keydown=(event:KeyboardEvent)=>{if(event.key==="Escape"&&!busy)close()};window.addEventListener("keydown",keydown);return()=>window.removeEventListener("keydown",keydown)},[busy,close]);
  return <div className="modal-backdrop" role="presentation" onMouseDown={event=>event.target===event.currentTarget&&close()}><section className="path-modal" role="dialog" aria-modal="true" aria-label={title}><h3>{title}</h3><form onSubmit={event=>{event.preventDefault();if(moving||value.trim())submit(value.trim())}}><label className="dialog-field"><span>{moving?"Destination":"Name"}</span>{moving?<select autoFocus value={value} onChange={event=>setValue(event.target.value)} disabled={busy}><option value="">Chats</option>{folders.map(folder=><option key={folder.path} value={folder.path}>{folder.path}</option>)}</select>:<input autoFocus value={value} onChange={event=>setValue(event.target.value)} disabled={busy}/>}</label><div className="modal-actions"><button type="button" onClick={close} disabled={busy}>Cancel</button><button className="primary" type="submit" disabled={busy||(!moving&&!value.trim())}>{busy?"Saving…":"Confirm"}</button></div></form></section></div>;
}

