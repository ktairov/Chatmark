import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import remarkMath from "remark-math";
import rehypeKatex from "rehype-katex";
import { normalizeMathMarkdown } from "./math-markdown";

export function MarkdownContent({children}:{children:string}){
  return <ReactMarkdown remarkPlugins={[remarkGfm,remarkMath]} rehypePlugins={[[rehypeKatex,{trust:false,strict:"ignore"}]]}>{normalizeMathMarkdown(children)}</ReactMarkdown>;
}
