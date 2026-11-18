import { useI18n } from "./i18n";
import { memo, useEffect, useRef, useState, type ComponentProps } from "react";
import ReactMarkdown, { defaultUrlTransform } from "react-markdown";
import remarkGfm from "remark-gfm";
import remarkMath from "remark-math";
import rehypeKatex from "rehype-katex";
import { Check, Copy } from "lucide-react";
import { openUrl } from "@tauri-apps/plugin-opener";
import type { Root, RootContent } from "mdast";
import { normalizeMathMarkdown } from "./math-markdown";
import { normalizeCodeFences } from "./code-fences";
import { rehypeCodeHighlight } from "./codeHighlight";
import { conversationLink, remarkConversationLinks } from "./conversationLinks";
import { useMarkdownNavigation } from "./MarkdownNavigation";
import "./code-highlight.css";

function remarkTableBreaks(){
  return (tree:Root)=>{
    const walk=(node:Root|RootContent)=>{
      if(node.type==="table")for(const row of node.children)for(const cell of row.children){
        let hasListItem=false;
        cell.children=cell.children.flatMap(child=>{
          if(child.type!=="html")return [child];
          if(/^<br\s*\/?\s*>$/i.test(child.value))return [{type:"break" as const}];
          if(!/^(?:\s*<\/?(?:ul|li)\s*>\s*)+$/i.test(child.value))return [child];
          const nodes:typeof cell.children=[];
          for(const tag of child.value.matchAll(/<\/?(?:ul|li)\s*>/gi)){
            if(/^<li/i.test(tag[0])){
              if(hasListItem)nodes.push({type:"break"});
              nodes.push({type:"text",value:"• "});
              hasListItem=true;
            }
          }
          return nodes;
        });
      }
      if("children" in node)for(const child of node.children)walk(child as RootContent);
    };
    walk(tree);
  };
}

function CodeBlock(props:ComponentProps<"pre">){
  const {t}=useI18n();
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
    <button type="button" className="markdown-code-copy" aria-label={copied ? t("Copied code") : t("Copy code")} title={copied ? t("Copied") : t("Copy code")} onClick={()=>void copy()}>{copied ? <Check aria-hidden="true"/> : <Copy aria-hidden="true"/>}</button>
    <pre ref={pre} {...props}/>
  </div>;
}

export const MarkdownContent=memo(function MarkdownContent({children,onOpenLinkError}:{children:string;onOpenLinkError?:(error:unknown)=>void}){
  const navigation=useMarkdownNavigation();
  const report=onOpenLinkError||navigation?.error;
  return <ReactMarkdown urlTransform={url=>conversationLink(url)?url:defaultUrlTransform(url)} remarkPlugins={[remarkGfm,remarkMath,remarkTableBreaks,remarkConversationLinks]} rehypePlugins={[rehypeCodeHighlight,[rehypeKatex,{trust:false,strict:"ignore"}]]} components={{
    table:({node: _node,...props})=><div className="markdown-table-scroll"><table {...props}/></div>,
    pre:({node: _node,...props})=><CodeBlock {...props}/>,
    a:({node: _node,href,...props})=><a href={href} {...props} onClick={event=>{
      event.preventDefault();
      if(!href)return;
      const target=conversationLink(href);
      if(target){
        if(!navigation){report?.(new Error("Conversation navigation is unavailable here."));return;}
        void navigation.open(target).catch(error=>report?.(error));return;
      }
      if(!/^(https?:|mailto:|tel:)/i.test(href)){
        report?.(new Error("This link cannot be opened outside Chatmark."));
        return;
      }
      void openUrl(href).catch(error=>report?.(error));
    }}/>,
  }}>{normalizeMathMarkdown(normalizeCodeFences(children))}</ReactMarkdown>;
});
