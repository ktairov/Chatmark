// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ChatgptAccount } from "./ChatgptAccount";
import { api, type ChatgptSession } from "./api";
import { deferred } from "./test/fixtures";

vi.mock("./api",()=>({api:{chatgptSession:vi.fn(),chatgptSignIn:vi.fn(),chatgptCancelSignIn:vi.fn(),chatgptRefresh:vi.fn(),chatgptSignOut:vi.fn()}}));
const empty:ChatgptSession={registered:false,signed_in:false,plan_enabled:false,expired:false,email:null,expires_at:null,earliest_refresh_at:null,can_refresh:false,warning:null};
const connected:ChatgptSession={...empty,registered:true,signed_in:true,plan_enabled:true,email:"person@example.com",expires_at:Math.floor(Date.now()/1000)+3600,can_refresh:true};
let host:HTMLDivElement;let root:Root;
beforeEach(()=>{
  vi.resetAllMocks();vi.useFakeTimers();Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});
  host=document.createElement("div");document.body.append(host);root=createRoot(host);
  vi.mocked(api.chatgptSession).mockResolvedValue(empty);vi.mocked(api.chatgptSignIn).mockResolvedValue(connected);
  vi.mocked(api.chatgptCancelSignIn).mockResolvedValue();vi.mocked(api.chatgptSignOut).mockResolvedValue({...empty,registered:true});
});
afterEach(async()=>{await act(async()=>root.unmount());host.remove();vi.useRealTimers()});
async function mount(saved=true){await act(async()=>root.render(<ChatgptAccount providerId="provider" saved={saved}/>))}
async function click(text:string){await act(async()=>[...host.querySelectorAll<HTMLButtonElement>("button")].find(button=>button.textContent===text||button.getAttribute("aria-label")===text)!.click())}

it("requires saving the provider before opening an authorization session",async()=>{
  await mount(false);expect(host.textContent).toContain("Save settings first");
  expect(api.chatgptSession).not.toHaveBeenCalled();expect(host.querySelector("button")).toBeNull();
});
it("keeps account details collapsed and exposes compact account actions",async()=>{
  vi.mocked(api.chatgptSession).mockResolvedValue(connected);
  await mount();
  expect(host.querySelector<HTMLDetailsElement>(".chatgpt-account-details")?.open).toBe(false);
  expect(host.querySelector("h4")).toBeNull();
  expect(host.querySelector(".chatgpt-account-summary")?.textContent).toContain("Signed in · Plan enabled");
  expect(host.querySelector('button[aria-label="Sign out"]')?.classList.contains("icon")).toBe(true);
  expect(host.querySelector('button[aria-label="Check session"]')?.classList.contains("icon")).toBe(true);
  expect(host.textContent).not.toMatch(/auth\.json|localStorage|credentials are stored/i);
});
it("distinguishes inaccessible Keychain from sign-out and retries without replacing the account",async()=>{
  const changed=vi.fn();
  vi.mocked(api.chatgptSession).mockRejectedValueOnce("Cannot read credentials (OSStatus -25293).").mockResolvedValueOnce(connected);
  await act(async()=>root.render(<ChatgptAccount providerId="provider" saved onAccountChange={changed}/>));
  expect(host.textContent).toContain("Unavailable — could not read credentials");
  expect(host.textContent).not.toContain("Not signed in");
  expect([...host.querySelectorAll<HTMLButtonElement>("button")].find(button=>button.textContent==="Continue with ChatGPT")?.disabled).toBe(true);
  await click("Retry session check");
  expect(api.chatgptSession).toHaveBeenCalledTimes(2);expect(host.textContent).toContain("person@example.com");
  expect(host.querySelector('[role="alert"]')).toBeNull();
  expect(api.chatgptSignIn).not.toHaveBeenCalled();expect(changed).not.toHaveBeenCalled();
});
it("does not mislabel a cancelled Keychain prompt as cancelled OAuth sign-in",async()=>{
  vi.mocked(api.chatgptSignIn).mockRejectedValue("Cannot read ChatGPT credentials (OSStatus -128). Keychain access was cancelled.");
  await mount();await click("Continue with ChatGPT");
  expect(host.querySelector('[role="alert"]')?.textContent).toContain("OSStatus -128");
  expect(host.textContent).not.toContain("Sign-in cancelled.");
});
it("signs in and distinguishes plan consent from verified inference",async()=>{
  await mount();await click("Continue with ChatGPT");
  expect(api.chatgptSignIn).toHaveBeenCalledWith("provider");
  expect(host.textContent).toContain("person@example.com");expect(host.textContent).toContain("Granted");
  expect(host.textContent).toContain("Signing in alone does not verify inference");expect(host.querySelector('input[type="password"]')).toBeNull();
});
it("retains identity-only sign-in without claiming plan access",async()=>{
  vi.mocked(api.chatgptSignIn).mockResolvedValue({...connected,plan_enabled:false});
  await mount();await click("Continue with ChatGPT");expect(host.textContent).toContain("Not granted");
  expect(host.textContent).toContain("Signed in");
});
it("cancels a pending browser callback and clears the waiting state",async()=>{
  const login=deferred<ChatgptSession>();vi.mocked(api.chatgptSignIn).mockReturnValue(login.promise);
  await mount();await click("Continue with ChatGPT");expect(host.textContent).toContain("Waiting for the local callback");
  await click("Cancel sign-in");expect(api.chatgptCancelSignIn).toHaveBeenCalledWith("provider");
  await act(async()=>login.reject("ChatGPT sign-in was cancelled."));
  expect(host.textContent).toContain("Sign-in cancelled.");expect(host.querySelector('[role="alert"]')).toBeNull();
});
it("cancels authorization when its settings screen is closed",async()=>{
  const login=deferred<ChatgptSession>();vi.mocked(api.chatgptSignIn).mockReturnValue(login.promise);
  await mount();await click("Continue with ChatGPT");
  await act(async()=>root.render(<div/>));expect(api.chatgptCancelSignIn).toHaveBeenCalledWith("provider");
  await act(async()=>login.resolve(connected));expect(host.textContent).not.toContain("person@example.com");
});
it("shows local sign-out and an unconfirmed remote revocation warning",async()=>{
  vi.mocked(api.chatgptSession).mockResolvedValue(connected);
  vi.mocked(api.chatgptSignOut).mockResolvedValue({...empty,registered:true,warning:"Remote revocation was not confirmed."});
  await mount();await click("Sign out");expect(api.chatgptSignOut).toHaveBeenCalledWith("provider");
  expect(host.textContent).toContain("Remote revocation was not confirmed");expect(host.textContent).toContain("Reconnect with ChatGPT");
});
it("renews near expiry and does not silently retry a failed refresh forever",async()=>{
  vi.mocked(api.chatgptSession).mockResolvedValue({...connected,expires_at:Math.floor(Date.now()/1000)+100});
  vi.mocked(api.chatgptRefresh).mockRejectedValue("Session renewal failed. Reconnect.");
  await mount();await act(async()=>vi.advanceTimersByTime(11000));
  expect(api.chatgptRefresh).toHaveBeenCalledTimes(1);expect(host.querySelector('[role="alert"]')?.textContent).toContain("Reconnect");
  await act(async()=>vi.advanceTimersByTime(60000));expect(api.chatgptRefresh).toHaveBeenCalledTimes(1);
  expect(host.querySelector('[aria-label="Sign out"]')).not.toBeNull();
});
it("offers reconnect after refresh clears an invalid session without starting OAuth automatically",async()=>{
  vi.mocked(api.chatgptSession).mockResolvedValueOnce(connected).mockResolvedValueOnce({...empty,registered:true,email:connected.email});
  vi.mocked(api.chatgptRefresh).mockRejectedValue("ChatGPT session is no longer valid (invalid_grant). Reconnect with ChatGPT in provider settings.");
  await mount();await click("Check session");
  expect(api.chatgptSession).toHaveBeenCalledTimes(2);
  expect(host.textContent).toContain("Reconnect with ChatGPT");expect(host.textContent).toContain("Not signed in");
  expect(host.querySelector('[aria-label="Sign out"]')).toBeNull();expect(api.chatgptSignIn).not.toHaveBeenCalled();
  await act(async()=>vi.advanceTimersByTime(120000));expect(api.chatgptRefresh).toHaveBeenCalledTimes(1);
  await click("Reconnect with ChatGPT");expect(api.chatgptSignIn).toHaveBeenCalledWith("provider");
});
it("does not apply a late account status to a different provider",async()=>{
  const old=deferred<ChatgptSession>();vi.mocked(api.chatgptSession).mockReturnValueOnce(old.promise).mockResolvedValueOnce(empty);
  await act(async()=>root.render(<ChatgptAccount providerId="first" saved/>));
  await act(async()=>root.render(<ChatgptAccount providerId="second" saved/>));
  await act(async()=>old.resolve(connected));expect(host.textContent).not.toContain("person@example.com");
});
