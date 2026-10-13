import { createContext, useContext, useMemo, useRef, type ReactNode } from "react";
import type { ConversationLink } from "./conversationLinks";

type Navigation={open:(target:ConversationLink)=>Promise<void>;error:(error:unknown)=>void};
const Context=createContext<Navigation|null>(null);

export function MarkdownNavigationProvider({open,onError,children}:{open:Navigation["open"];onError:Navigation["error"];children:ReactNode}){
  const current=useRef({open,onError});current.current={open,onError};
  const value=useMemo<Navigation>(()=>({open:target=>current.current.open(target),error:error=>current.current.onError(error)}),[]);
  return <Context.Provider value={value}>{children}</Context.Provider>;
}
export const useMarkdownNavigation=()=>useContext(Context);
