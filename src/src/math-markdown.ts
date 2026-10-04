// remark-math parses dollar delimiters, while models also commonly emit LaTeX
// \(...\) and \[...\]. Convert only complete pairs outside Markdown code.
function isCurrencyDollar(source: string, index: number): boolean {
  if (source[index - 1] === "\\" || source[index - 1] === "$") return false;
  const amount = /^\$\d[\d,.]*/.exec(source.slice(index));
  if (!amount) return false;
  const remainder = source.slice(index + amount[0].length);
  if (remainder.startsWith("$") || /^[a-zA-Z]+\$/.test(remainder)) return false;
  const next = remainder.trimStart();
  if (next.startsWith("(")) {
    const parenthetical = /^\(([^)\n]*)\)([^\n]*)/.exec(next);
    if (parenthetical && /\$/.test(parenthetical[2]) &&
      (/^\s*\$/.test(parenthetical[2]) || /[+*/=^_\\]/.test(parenthetical[1]))) return false;
  } else if (/^[+\-*/=^_{}\\[%]/.test(next)) return false;
  if (/^[<>]/.test(next) && !/^<br\s*\/?\s*>/i.test(next)) return false;
  return true;
}

function normalizeSegment(source: string): string {
  let result = "";
  let codeTicks = 0;
  for (let index = 0; index < source.length;) {
    if (source[index] === "`") {
      let end = index + 1;
      while (source[end] === "`") end++;
      const count = end - index;
      if (codeTicks === 0) codeTicks = count;
      else if (count === codeTicks) codeTicks = 0;
      result += source.slice(index, end);
      index = end;
      continue;
    }
    if (!codeTicks && source[index] === "$" && isCurrencyDollar(source, index)) {
      result += "\\$";
      index++;
      continue;
    }
    const opener = source.slice(index, index + 2);
    if (!codeTicks && (opener === "\\(" || opener === "\\[") && source[index - 1] !== "\\") {
      const closer = opener === "\\(" ? "\\)" : "\\]";
      const end = source.indexOf(closer, index + 2);
      if (end !== -1) {
        const formula = source.slice(index + 2, end).trim();
        if (formula) {
          const before = source.slice(source.lastIndexOf("\n", index - 1) + 1, index);
          const nextLine = source.indexOf("\n", end + 2);
          const after = source.slice(end + 2, nextLine === -1 ? undefined : nextLine);
          const display = opener === "\\[" && !before.trim() && !after.trim();
          result += display ? `$$\n${before}${formula}\n${before}$$` : `$${formula}$`;
          index = end + 2;
          continue;
        }
      }
    }
    result += source[index++];
  }
  return result;
}

export function normalizeMathMarkdown(source: string): string {
  let result = "";
  let plain = "";
  let fence: { marker: string; length: number } | null = null;
  for (const line of source.match(/[^\n]*(?:\n|$)/g) || []) {
    if (!line) continue;
    const marker = /^ {0,3}(`{3,}|~{3,})/.exec(line)?.[1];
    if (!fence && marker) {
      result += normalizeSegment(plain) + line;
      plain = "";
      fence = { marker: marker[0], length: marker.length };
    } else if (fence) {
      result += line;
      const closing = line.trim();
      const { marker: fenceMarker, length: fenceLength } = fence;
      if (closing.length >= fenceLength && [...closing].every(character => character === fenceMarker)) fence = null;
    } else {
      plain += line;
    }
  }
  return result + normalizeSegment(plain);
}
