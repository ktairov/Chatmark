import { describe,expect,it } from "vitest";
import { normalizeCodeFences } from "./code-fences";

export const rustMarkdownExample=[
  "impl State {", "    fn new() -> Self {", '        let text = r#"',
  "# Hello", "", "This is **Markdown**.", "", "```rust", "fn main() {", '    println!("Hello!");', "}", "```", '"#;',
  "        Self { markdown: markdown::parse(text).collect() }", "    }", "}",
].join("\n");

describe("Rust examples containing Markdown",()=>{
  it("lengthens the outer fence without changing embedded Markdown or Rust code",()=>{
    const source="```rust\n"+rustMarkdownExample+"\n```\n\nThis is **prose**.";
    expect(normalizeCodeFences(source)).toBe("````rust\n"+rustMarkdownExample+"\n````\n\nThis is **prose**.");
  });
  it("handles streamed unfinished raw strings and preserves correct long fences",()=>{
    const partial='```rust\nlet text = r##"\n```rust\nfn main() {}\n```';
    expect(normalizeCodeFences(partial)).toBe(partial.replace(/^```rust/,"````rust"));
    const valid="````rust\n"+rustMarkdownExample+"\n````";
    expect(normalizeCodeFences(valid)).toBe(valid);
  });
  it("does not interpret raw-string-looking comments, ordinary strings or character literals",()=>{
    for(const code of ['// let text = r#"', '/* nested /* r#" */ comment */', 'let example = "r#\\\"";', "let quote = '\"';"]) {
      const source="```rust\n"+code+"\n```\n\nAfter.\n\n```python\nprint('done')\n```";
      expect(normalizeCodeFences(source)).toBe(source);
    }
  });
  it("leaves other languages, tilde fences and valid multiple code blocks untouched",()=>{
    for(const source of ["~~~rust\n"+rustMarkdownExample+"\n~~~", "```text\n```rust\ntext\n```", "```rust\nfn first() {}\n```\n\nText.\n\n```rust\nfn second() {}\n``` "]) {
      expect(normalizeCodeFences(source)).toBe(source);
    }
  });
});
