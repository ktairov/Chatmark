import rehypeHighlight from "rehype-highlight";
import python from "highlight.js/lib/languages/python";
import javascript from "highlight.js/lib/languages/javascript";
import typescript from "highlight.js/lib/languages/typescript";
import json from "highlight.js/lib/languages/json";
import bash from "highlight.js/lib/languages/bash";
import rust from "highlight.js/lib/languages/rust";
import go from "highlight.js/lib/languages/go";
import c from "highlight.js/lib/languages/c";
import cpp from "highlight.js/lib/languages/cpp";
import sql from "highlight.js/lib/languages/sql";
import xml from "highlight.js/lib/languages/xml";
import css from "highlight.js/lib/languages/css";
import yaml from "highlight.js/lib/languages/yaml";

const highlight = rehypeHighlight({
  languages: { python, javascript, typescript, json, bash, rust, go, c, cpp, sql, xml, css, yaml },
  aliases: { xml: ["html"], bash: ["shell"], go: ["golang"] },
  plainText: ["text", "txt", "plain", "plaintext", "none"],
  detect: false,
});

// Grammar registration is shared across messages; each transform receives its
// own Markdown tree. Only explicit language labels enable highlighting.
export function rehypeCodeHighlight() { return highlight; }
