import type { Root, RootContent, PhrasingContent } from "mdast";

export type ConversationLink = {id:string;messageId:string|null} | {path:string;messageId:string|null};
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function conversationLink(href:string):ConversationLink|null {
  try {
    const internal=href.match(/^chatmark:\/\/conversation\/([^/#?]+)(?:#([^/?#]+))?$/i);
    if(internal){
      const id=decodeURIComponent(internal[1]);const messageId=internal[2]?decodeURIComponent(internal[2]):null;
      if(!uuid.test(id)||messageId&&(messageId.length>200||!/^[-\w:.]+$/.test(messageId)))return null;
      return {id,messageId};
    }
    if(/^[a-z][a-z\d+.-]*:/i.test(href)||href.startsWith("//"))return null;
    const [rawPath,rawFragment,...extra]=href.split("#");
    if(extra.length)return null;
    const path=decodeURIComponent(rawPath).replace(/^\.\//,"");
    const messageId=rawFragment?decodeURIComponent(rawFragment):null;
    if(!path.endsWith(".md")||path.startsWith("/")||/[\\?\u0000-\u001f\u007f]/.test(path)||path.length>1024)return null;
    if(path.split("/").some(segment=>!segment||segment==="."||segment===".."))return null;
    if(messageId&&(messageId.length>200||!/^[-\w:.]+$/.test(messageId)))return null;
    return {path,messageId};
  }catch{return null}
}

export function remarkConversationLinks(){
  return (tree:Root)=>{
    const walk=(node:Root|RootContent|PhrasingContent)=>{
      if(!("children" in node)||node.type==="link"||node.type==="linkReference")return;
      const children=node.children as (RootContent|PhrasingContent)[];
      for(let index=0;index<children.length;index++){
        const child=children[index];
        if(child.type==="inlineCode"&&conversationLink(child.value)){
          const url=encodeURI(child.value);
          children[index]={type:"link",url,children:[child]};
          // A bold title followed by an explicit parenthesized file path has an unambiguous source.
          const separator=children[index-1];const title=children[index-2];
          if(separator?.type==="text"&&/^\s*\([^()\n]*$/.test(separator.value)&&title?.type==="strong"){
            children[index-2]={type:"link",url,children:[title]};
          }
        }else walk(child);
      }
    };
    walk(tree);
  };
}
