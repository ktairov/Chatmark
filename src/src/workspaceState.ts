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
