import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import remarkMath from "remark-math";
import rehypeKatex from "rehype-katex";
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

export function MarkdownContent({children}:{children:string}){
  return <ReactMarkdown remarkPlugins={[remarkGfm,remarkMath,remarkTableBreaks]} rehypePlugins={[[rehypeKatex,{trust:false,strict:"ignore"}]]}>{normalizeMathMarkdown(children)}</ReactMarkdown>;
}
