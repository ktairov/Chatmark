import { useEffect, useRef, useState, type ComponentProps } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import remarkMath from "remark-math";
import rehypeKatex from "rehype-katex";
import { Check, Copy } from "lucide-react";
import { openUrl } from "@tauri-apps/plugin-opener";
import type { Root, RootContent } from "mdast";
import { normalizeMathMarkdown } from "./math-markdown";

function remarkTableBreaks(){
  return (tree:Root)=>{
    const walk=(node:Root|RootContent)=>{
      if(node.type==="table")for(const row of node.children)for(const cell of row.children){
        cell.children=cell.children.map(child=>child.type==="html"&&/^<br\s*\/?\s*>$/i.test(child.value)?{type:"break" as const}:child);
      }
      if("children" in node)for(const child of node.children)walk(child as RootContent);
    };
    walk(tree);
  };
}

function CodeBlock(props:ComponentProps<"pre">){
  const pre=useRef<HTMLPreElement>(null);
  const resetTimer=useRef<ReturnType<typeof setTimeout>|null>(null);
  const [copied,setCopied]=useState(false);
  useEffect(()=>()=>{if(resetTimer.current)clearTimeout(resetTimer.current)},[]);
  const copy=async()=>{
    const code=pre.current?.querySelector("code")?.textContent;
    if(code==null)return;
    try{
      await navigator.clipboard.writeText(code);
      setCopied(true);
      if(resetTimer.current)clearTimeout(resetTimer.current);
      resetTimer.current=setTimeout(()=>setCopied(false),2000);
    }catch{
      setCopied(false);
    }
  };
  return <div className="markdown-code-block">
    <button type="button" className="markdown-code-copy" aria-label={copied?"Copied code":"Copy code"} title={copied?"Copied":"Copy code"} onClick={()=>void copy()}>{copied?<Check aria-hidden="true"/>:<Copy aria-hidden="true"/>}</button>
    <pre ref={pre} {...props}/>
  </div>;
}

export function MarkdownContent({children,onOpenLinkError}:{children:string;onOpenLinkError?:(error:unknown)=>void}){
  return <ReactMarkdown remarkPlugins={[remarkGfm,remarkMath,remarkTableBreaks]} rehypePlugins={[[rehypeKatex,{trust:false,strict:"ignore"}]]} components={{
    table:({node: _node,...props})=><div className="markdown-table-scroll"><table {...props}/></div>,
    pre:({node: _node,...props})=><CodeBlock {...props}/>,
    a:({node: _node,href,...props})=><a href={href} {...props} onClick={event=>{
      event.preventDefault();
      if(!href)return;
      if(!/^(https?:|mailto:|tel:)/i.test(href)){
        onOpenLinkError?.(new Error("This link cannot be opened outside Chatmark."));
        return;
      }
      void openUrl(href).catch(error=>onOpenLinkError?.(error));
    }}/>,
  }}>{normalizeMathMarkdown(children)}</ReactMarkdown>;
}
