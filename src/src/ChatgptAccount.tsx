import { useI18n } from "./i18n";
import { useEffect, useRef, useState } from "react";
import { LogIn, LogOut, RefreshCw } from "lucide-react";
import { api, type ChatgptSession } from "./api";
import { errorMessage } from "./model";
import "./chatgpt-account.css";

export function ChatgptAccount({providerId, saved,onAccountChange}:{providerId:string;saved:boolean;onAccountChange?:()=>void}) {
  const {t}=useI18n();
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
        if(action==="sign-in"&&message==="ChatGPT sign-in was cancelled.")setInfo(t("Sign-in cancelled."));else setError(message);
        setRefreshBlocked(true);
        if(action==="refresh") {
          // Refresh may have cleared an unusable token set. Re-read the public
          // state so Reconnect is offered without reopening settings.
          const status=await api.chatgptSession(providerId).catch(()=>null);
          if(revision.current===current&&status)setSession(status);
        }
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

  return <section className="chatgpt-account" aria-label={t("ChatGPT account")}>
    {!saved ? <p>{t("Save settings first, then reopen this connection to sign in.")}</p> : <>
      <div className="chatgpt-account-summary"><div>
        <strong title={session?.email||undefined}>{!session ? t("Account not checked") : session.email || (session.signed_in ? t("Verified ChatGPT account") : t("Not signed in"))}</strong>
        <span>{busy==="load" ? t("Checking…") : !session ? t("Unavailable — could not read credentials") : session.signed_in ? (session.expired ? t("Expired — reconnect or renew") : t("Signed in · {value0}",{value0:session.plan_enabled ? t("Plan enabled") : t("Plan permission not granted")})) : t("Not signed in")}</span>
      </div>
      <div className="chatgpt-account-actions">
        {!session?.signed_in&&<button className="primary" disabled={!!busy||!session} onClick={()=>void perform("sign-in")}><LogIn/>{session?.registered ? t("Reconnect with ChatGPT") : t("Continue with ChatGPT")}</button>}
        {!session&&!!error&&<button disabled={!!busy} onClick={()=>void perform("load")}><RefreshCw/>{t("Retry session check")}</button>}
        {session?.signed_in&&<>
          {session.can_refresh&&<button className="icon" title={t("Check session")} aria-label={t("Check session")} disabled={!!busy} onClick={()=>void perform("refresh")}><RefreshCw/></button>}
          <button className="icon" title={t("Sign out")} aria-label={t("Sign out")} disabled={!!busy} onClick={()=>void perform("sign-out")}><LogOut/></button>
        </>}
        {busy==="sign-in"&&<button onClick={()=>void api.chatgptCancelSignIn(providerId).catch(error=>setError(errorMessage(error)))}>{t("Cancel sign-in")}</button>}
      </div></div>
      <details className="chatgpt-account-details"><summary>{t("Account details")}</summary>
        <dl><dt>{t("Plan permission")}</dt><dd>{!session ? t("Unknown") : session.signed_in ? (session.plan_enabled ? t("Granted") : t("Not granted")) : t("Not authorized")}</dd></dl>
        {session?.signed_in&&<button disabled={!!busy} onClick={()=>void perform("sign-in")}><LogIn/>{t("Reconnect with ChatGPT")}</button>}
        <p>{t("Signing in alone does not verify inference or available plan usage. Images require a vision-capable model. Local tools are available when enabled; use file-reading tools for other workspace documents.")}</p>
        <p>{t("Add a separate ChatGPT Plan connection for another account or workspace.")}</p>
      </details>
      {busy==="sign-in"&&<p role="status">{t("Complete sign-in in your browser. Waiting for the local callback…")}</p>}
      {busy==="sign-out"&&<p role="status">{t("Signing out and revoking the renewable session…")}</p>}
      {busy==="refresh"&&<p role="status">{t("Checking session renewal…")}</p>}
    </>}
    {info && <p role="status">{info}</p>}
    {session?.warning && <p role="status">{session.warning}</p>}
    {error && <p className="provider-error" role="alert">{error}</p>}
  </section>;
}
