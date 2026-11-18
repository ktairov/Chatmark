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
  it("renders LaTeX bracket formulas embedded in paragraphs",()=>{
    const html=render(String.raw`A limit: \[ \int_a^b f(x)\,dx = F(b)-F(a) \] where x is real. Also \(\Delta x\).`);
    expect(html.match(/class="katex"/g)).toHaveLength(2);
    expect(html).not.toContain("\\[");
    expect(html).not.toContain("katex-error");
  });
  it("renders standalone LaTeX display formulas but leaves code unchanged",()=>{
    const html=render("Before\n\n\\[\\frac{d}{dx}F(x)=f(x)\\]\n\n`\\[not math\\]`\n\n```text\n\\[also not math\\]\n```");
    expect(html).toContain('class="katex-display"');
    expect(html).toContain("not math");
  });
  it("keeps display formulas inside Markdown list items",()=>{
    const html=render("- **Substitution:**\n  \\[\n  \\int f(g(x))g'(x)\\,dx\n  \\]\n- **Integration by parts:**\n  \\[\n  \\int u\\,dv = uv - \\int v\\,du\n  \\]\n- **Partial fractions** (for rational functions)");
    expect(html.match(/class="katex-display"/g)).toHaveLength(2);
    expect(html.match(/<li>/g)).toHaveLength(3);
    expect(html.match(/<annotation encoding="application\/x-tex">\s*\\int/g)).toHaveLength(2);
    expect(html).toContain("Partial fractions");
    expect(html).not.toContain("katex-error");
  });
  it("renders br tags as line breaks inside table cells only",()=>{
    const html=render("| Step | Questions |\n| --- | --- |\n| 1 | First?<br>Second?<br />Third?<BR/>Fourth? |\n\nOutside <br> stays literal.\n\n`<br>` stays code.");
    expect(html).toMatch(/First\?<br\/>\s*Second\?<br\/>\s*Third\?<br\/>\s*Fourth\?/);
    expect(html).toContain("Outside &lt;br&gt; stays literal.");
    expect(html).toContain("<code>&lt;br&gt;</code>");
  });
  it("renders HTML list tags as bullet lines inside table cells only",()=>{
    const html=render("| Models | Notes |\n| --- | --- |\n| Intel Core Ultra | <ul><li>Core Ultra X9 (16 CPU cores)</li><li>Core Ultra X7 (**faster GPU**)</li></ul> |\n\nOutside <ul><li>stays literal</li></ul>.");
    expect(html).toMatch(/<td>• Core Ultra X9 \(16 CPU cores\)<br\/>\s*• Core Ultra X7 \(<strong>faster GPU<\/strong>\)<\/td>/);
    expect(html).toContain("Outside &lt;ul&gt;&lt;li&gt;stays literal&lt;/li&gt;&lt;/ul&gt;.");
  });
  it("does not interpret unsupported HTML in table lists",()=>{
    const html=render("| Notes |\n| --- |\n| <ul><li>Safe</li><script>alert(1)</script></ul> |");
    expect(html).toContain("• Safe");
    expect(html).toContain("&lt;script&gt;alert(1)&lt;/script&gt;");
    expect(html).not.toContain("<script>");
  });
  it("preserves bold and italic formatting in short table cells",()=>{
    const html=render("| Type | State |\n| --- | --- |\n| **Yes** | *No* |\n| ***Both*** | OK |");
    expect(html).toContain('<div class="markdown-table-scroll"><table>');
    expect(html).toContain("<td><strong>Yes</strong></td>");
    expect(html).toContain("<td><em>No</em></td>");
    expect(html).toContain("<td><em><strong>Both</strong></em></td>");
  });
  it("adds a copy control to fenced code, not inline code",()=>{
    const html=render("`inline`\n\n```js\nconst answer = 42;\n```");
    expect(html.match(/aria-label="Copy code"/g)).toHaveLength(1);
    expect(html).toContain("<code>inline</code>");
    expect(html).toMatch(/<code class="[^"]*language-js[^"]*"/);
  });
  it.each([
    ["python", "def greet(name):\n    return 'Hello'\n"],
    ["javascript", "const answer = 42;\n"],
    ["typescript", "interface User { name: string; }\n"],
    ["json", '{"answer": 42}\n'],
    ["bash", 'echo "$HOME"\n'],
    ["rust", "fn main() { let answer = 42; }\n"],
    ["go", "package main\nfunc main() { return }\n"],
    ["c", "#include <stdio.h>\nint main(void) { return 0; }\n"],
    ["cpp", "#include <vector>\ntemplate<typename T> class Buffer {};\n"],
    ["c++", "std::vector<int> values = {1, 2, 3};\n"],
    ["cc", "constexpr int answer = 42;\n"],
    ["cxx", "template<typename T> T identity(T value) { return value; }\n"],
    ["hpp", "#pragma once\nclass Widget { public: virtual ~Widget() = default; };\n"],
    ["sql", "SELECT name FROM users WHERE active = TRUE;\n"],
    ["html", '<div class="greeting">Hello</div>\n'],
    ["css", ".greeting { color: red; }\n"],
    ["yaml", "enabled: true\ncount: 42\n"],
    ["py", "import math\nprint(math.pi)\n"],
    ["golang", "package main\nfunc main() {}\n"],
  ])("highlights explicitly labelled %s blocks",(language,code)=>{
    const html=render(`\`\`\`${language}\n${code}\`\`\``);
    expect(html).toContain(`language-${language}`);
    expect(html).toMatch(/<span class="hljs-/);
    expect(html).toContain('aria-label="Copy code"');
  });
  it("leaves inline, unlabelled, text and unknown code readable",()=>{
    const html=render("`return 42`\n\n```\nreturn 42\n```\n\n```text\nreturn 42\n```\n\n```unknown-language\nreturn 42\n```");
    expect(html).not.toMatch(/<span class="hljs-/);
    expect(html.match(/return 42/g)).toHaveLength(4);
  });
  it("highlights an unfinished Python fence while keeping source text escaped",()=>{
    const html=render("```python\ndef greet():\n    return '<script>alert(1)</script>'");
    expect(html).toContain('class="hljs-keyword"');
    expect(html).toContain("&lt;script&gt;alert(1)&lt;/script&gt;");
    expect(html).not.toContain("<script>");
  });
  it("does not render arbitrary HTML in table cells",()=>{
    const html=render("| Text |\n| --- |\n| Safe<br><img src=x onerror=alert(1)> | ");
    expect(html).toContain("Safe<br/>");
    expect(html).toContain("&lt;img src=x onerror=alert(1)&gt;");
    expect(html).not.toContain("<img");
  });
  it("keeps currency amounts from swallowing table breaks as math",()=>{
    const html=render("| Key Questions |\n| --- |\n| • **Market cap > $5 bn?** <br> • **Free cash flow > $5 bn?** <br> • ROIC > 10%? |");
    expect(html.match(/<br\/>/g)).toHaveLength(2);
    expect(html).toContain("Market cap &gt; $5 bn?");
    expect(html).toContain("Free cash flow &gt; $5 bn?");
    expect(html).not.toContain('class="katex"');
  });
  it("still renders dollar-delimited numeric formulas",()=>{
    const html=render("Calculate $5 + 2 = 7$, $5x$, and $5 (x+1)$.");
    expect(html.match(/class="katex"/g)).toHaveLength(3);
  });
  it("renders escaped dollar signs inside price formulas without breaking table cells",()=>{
    const html=render(String.raw`| Item | Calculation | Cost |
| --- | --- | --- |
| Storage | $(500\text{ GB} - 10\text{ GB free}) \times \$0.015$ | **$\$7.35$** |
| Writes | $(1\text{ million} - 1\text{ million free}) \times \$4.50/\text{million}$ | **$\$0.00$** |
| Estimate | $500\text{ GB}\times \$0.00695$ (from $\$6.95/\text{TB}$) | **$\approx \$8.48$ / month** |`);
    expect(html).not.toContain("katex-error");
    expect(html.match(/class="katex"/g)).toHaveLength(7);
    expect(html).toContain("7.35");
    expect(html).toContain("8.48");
  });
  it("renders dollar symbols in bracket, display, and nested text formulas",()=>{
    const html=render(String.raw`Inline: \(\$7.35\). Nested: $\text{Price: \$7.35}$.

$$
\text{Total} = \$7.35
$$`);
    expect(html).not.toContain("katex-error");
    expect(html.match(/class="katex"/g)).toHaveLength(3);
    expect(html).toContain('class="katex-display"');
    expect(html).toContain("$");
  });
  it("preserves escaped currency outside math and literal formulas in code",()=>{
    const html=render("A price: \\$7.35. Code: `$\\$7.35$`.\n\n~~~text\n$\\$7.35$\n~~~");
    expect(html).not.toContain('class="katex"');
    expect(html).toContain("A price: $7.35");
    expect(html).toContain("$\\$7.35$");
    expect(html).toContain("<code>$\\$7.35$</code>");
    expect(html).not.toContain("textdollar");
  });
  it("keeps currency amounts and code samples readable",()=>{
    const html=render("The price is $5 and the budget is $10. Code: `$5`.");
    expect(html).toContain("$5 and the budget is $10");
    expect(html).toContain("<code>$5</code>");
    expect(html).not.toContain('class="katex"');
  });
  it("keeps a parenthetical explanation after a price from becoming math",()=>{
    const html=render("If a company is worth $100, an investor won't buy it for $95 (which they might think is cheap). They will wait until the price drops to $60 or $70.");
    expect(html).toContain("$95 (which they might think is cheap)");
    expect(html).toContain("$60 or $70");
    expect(html).not.toContain('class="katex"');
    expect(html).not.toContain("katex-error");
  });
});

it("renders embedded Markdown in a Rust raw string as one copyable code block",()=>{
  const code=["impl State {",'    let text = r#"',"# Hello","","This is **Markdown**.","","```rust","fn main() {}","```",'"#;',"    Self { markdown: markdown::parse(text).collect() }","}"].join("\n");
  const html=render("```rust\n"+code+"\n```\n\nThis is **prose**.");
  expect(html.match(/aria-label="Copy code"/g)).toHaveLength(1);
  expect(html.match(/<pre>/g)).toHaveLength(1);
  expect(html).toContain("<strong>prose</strong>");
  expect(html).not.toContain("<h1>");
  const plainCode=html.match(/<code[^>]*>([\s\S]*?)<\/code>/)![1].replace(/<[^>]+>/g,"").replace(/&quot;/g,'"').replace(/&#x27;/g,"'").replace(/&amp;/g,"&").replace(/&lt;/g,"<").replace(/&gt;/g,">");
  expect(plainCode).toBe(code+"\n");
});
