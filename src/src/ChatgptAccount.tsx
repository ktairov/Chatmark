import { useEffect, useRef, useState } from "react";
import { LogIn, LogOut, RefreshCw } from "lucide-react";
import { api, type ChatgptSession } from "./api";
import { errorMessage } from "./model";
import "./chatgpt-account.css";

export function ChatgptAccount({providerId, saved,onAccountChange}:{providerId:string;saved:boolean;onAccountChange?:()=>void}) {
  const [session,setSession] = useState<ChatgptSession|null>(null);
  const [busy,setBusy] = useState<"load"|"sign-in"|"refresh"|"sign-out"|null>(saved?"load":null);
  const [error,setError] = useState("");
  const [info,setInfo] = useState("");
  const [refreshBlocked,setRefreshBlocked] = useState(false);
  const revision = useRef(0);
  const signingIn = useRef(false);

  useEffect(()=>{
    const current=++revision.current;
    signingIn.current=false;setSession(null);setError("");setInfo("");setBusy(saved?"load":null);
    if(saved)void api.chatgptSession(providerId).then(value=>{if(revision.current===current)setSession(value)})
      .catch(error=>{if(revision.current===current)setError(errorMessage(error))})
      .finally(()=>{if(revision.current===current)setBusy(null)});
    return ()=>{
      revision.current++;
      if(signingIn.current)void api.chatgptCancelSignIn(providerId).catch(()=>{});
    };
  },[providerId,saved]);

  async function perform(action:"load"|"sign-in"|"refresh"|"sign-out") {
    const current=revision.current;
    setBusy(action);setError("");setInfo("");setRefreshBlocked(false);
    signingIn.current=action==="sign-in";
    try {
      const result=await (action==="load"?api.chatgptSession(providerId):action==="sign-in"?api.chatgptSignIn(providerId):action==="refresh"?api.chatgptRefresh(providerId):api.chatgptSignOut(providerId));
      if(revision.current===current){setSession(result);if(action==="sign-in"||action==="sign-out")onAccountChange?.();}
    } catch(error) {
      if(revision.current===current){
        const message=errorMessage(error);
        if(action==="sign-in"&&message==="ChatGPT sign-in was cancelled.")setInfo("Sign-in cancelled.");else setError(message);
        setRefreshBlocked(true);
      }
    } finally {if(revision.current===current){signingIn.current=false;setBusy(null);}}
  }

  useEffect(()=>{
    if(!session?.signed_in||!session.can_refresh||!session.expires_at||busy||refreshBlocked)return;
    const due=Math.max(session.expires_at-90,session.earliest_refresh_at||0);
    const delay=Math.max(5000,Math.min(2_147_000_000,due*1000-Date.now()));
    const timer=window.setTimeout(()=>void perform("refresh"),delay);
    return ()=>window.clearTimeout(timer);
  },[session,busy,refreshBlocked]);

  return <section className="chatgpt-account" aria-label="ChatGPT account">
    <h4>ChatGPT Plan</h4>
    <p>Sign in through your browser. Credentials stay in macOS Keychain, outside your workspace and settings backup.</p>
    {!saved?<p>Save settings first, then reopen this connection to sign in.</p>:<>
      <dl>
        <dt>Account</dt><dd>{!session?"Unknown — session not checked":session.email||(session.signed_in?"Verified ChatGPT account":"Not signed in")}</dd>
        <dt>Session</dt><dd>{busy==="load"?"Checking…":!session?"Unavailable — could not read Keychain":session.signed_in?(session.expired?"Expired — reconnect or renew":"Signed in"):"Not signed in"}</dd>
        <dt>Plan permission</dt><dd>{!session?"Unknown":session.signed_in?(session.plan_enabled?"Granted":"Not granted"):("Not authorized")}</dd>
      </dl>
      <div className="chatgpt-account-actions">
        <button className="primary" disabled={!!busy||!session} onClick={()=>void perform("sign-in")}><LogIn/>{session?.registered?"Reconnect with ChatGPT":"Continue with ChatGPT"}</button>
        {!session&&!!error&&<button disabled={!!busy} onClick={()=>void perform("load")}><RefreshCw/>Retry Keychain access</button>}
        {session?.signed_in&&<>
          {session.can_refresh&&<button disabled={!!busy} onClick={()=>void perform("refresh")}><RefreshCw/>Check session</button>}
          <button disabled={!!busy} onClick={()=>void perform("sign-out")}><LogOut/>Sign out</button>
        </>}
        {busy==="sign-in"&&<button onClick={()=>void api.chatgptCancelSignIn(providerId).catch(error=>setError(errorMessage(error)))}>Cancel sign-in</button>}
      </div>
      {busy==="sign-in"&&<p role="status">Complete sign-in in your browser. Waiting for the local callback…</p>}
      {busy==="sign-out"&&<p role="status">Signing out and revoking the renewable session…</p>}
      {busy==="refresh"&&<p role="status">Checking session renewal…</p>}
    </>}
    <p className="chatgpt-stage-note">Load the account's model catalog below, select a model and save settings to use it in chat. Signing in alone does not verify inference or available plan usage. Tools and binary attachments are not supported by this connection yet; turn Tools off for text chat.</p>
    <p>Add a separate ChatGPT Plan connection for another account or workspace.</p>
    {info&&<p role="status">{info}</p>}
    {session?.warning&&<p role="status">{session.warning}</p>}
    {error&&<p className="provider-error" role="alert">{error}</p>}
  </section>;
}
