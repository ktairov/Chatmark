import { renderToStaticMarkup } from "react-dom/server";
import { describe,expect,it } from "vitest";
import { MarkdownContent } from "./MarkdownContent";

const render=(text:string)=>renderToStaticMarkup(<MarkdownContent>{text}</MarkdownContent>);

describe("message Markdown",()=>{
  it("renders the inline formulas from the reported headings",()=>{
    const html=render(String.raw`## Diodes ($\text{D}$) and Transistors ($\text{Q}$ / $\text{T}$)`);
    expect(html).toContain("<h2>");
    expect(html.match(/class="katex"/g)).toHaveLength(3);
    expect(html).toContain("<math");
    expect(html).not.toContain("katex-error");
  });
  it("renders block formulas while preserving literal math in code",()=>{
    const html=render("$$\n\\frac{1}{2} \\sqrt{x}\n$$\n\n`$x$`\n\n```text\n$y$\n```");
    expect(html).toContain('class="katex-display"');
    expect(html).toContain("<code>$x$</code>");
    expect(html).toContain('$y$\n</code>');
    expect(html).not.toContain("katex-error");
  });
  it("keeps an incomplete streamed formula readable",()=>{
    const html=render(String.raw`Answer $\frac{1}{`);
    expect(html).toContain("Answer");
    expect(html).toContain("\\frac{1}{");
  });
});
