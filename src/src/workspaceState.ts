export type WorkspaceViewState = {activeId:string;folder:string;archive:boolean};
const key=(root:string)=>`chatmark-workspace-state:${encodeURIComponent(root)}`;

export function readWorkspaceState(root:string):WorkspaceViewState {
  try {
    const value=JSON.parse(localStorage.getItem(key(root))||"null");
    if(value&&typeof value.activeId==="string"&&typeof value.folder==="string"&&typeof value.archive==="boolean")return value;
  } catch {/* Ignore damaged local UI state. */}
  return {activeId:"",folder:"",archive:false};
}

export function writeWorkspaceState(root:string,state:WorkspaceViewState):void {
  localStorage.setItem(key(root),JSON.stringify(state));
}

const toolsKey=(root:string,id:string)=>`chatmark-tools-enabled:${encodeURIComponent(root)}:${encodeURIComponent(id)}`;
const webToolsKey=(root:string,id:string)=>`chatmark-web-tools-enabled:${encodeURIComponent(root)}:${encodeURIComponent(id)}`;

export function readChatToolsEnabled(root:string,id:string):boolean {
  return localStorage.getItem(toolsKey(root,id))==="true";
}

export function writeChatToolsEnabled(root:string,id:string,enabled:boolean):void {
  if(enabled)localStorage.setItem(toolsKey(root,id),"true");
  else localStorage.removeItem(toolsKey(root,id));
}

export function readChatWebToolsEnabled(root:string,id:string):boolean {
  return localStorage.getItem(webToolsKey(root,id))==="true";
}

export function writeChatWebToolsEnabled(root:string,id:string,enabled:boolean):void {
  if(enabled)localStorage.setItem(webToolsKey(root,id),"true");
  else localStorage.removeItem(webToolsKey(root,id));
}

export function moveChatToolsPreference(root:string,fromId:string,toId:string):void {
  if(readChatToolsEnabled(root,fromId))writeChatToolsEnabled(root,toId,true);
  if(readChatWebToolsEnabled(root,fromId))writeChatWebToolsEnabled(root,toId,true);
  localStorage.removeItem(toolsKey(root,fromId));
  localStorage.removeItem(webToolsKey(root,fromId));
}
