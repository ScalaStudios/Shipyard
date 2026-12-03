export type Segment = { text: string; fg?: number; bold?: boolean; dim?: boolean; italic?: boolean; underline?: boolean };

const ESCAPE = /\x1b\[([0-9;?]*)([A-Za-z])|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[()][0-9A-Za-z]/g;

function lastFrame(line: string) {
  const trimmed = line.replace(/[\r\n]+$/, "");
  return trimmed.slice(trimmed.lastIndexOf("\r") + 1);
}

export function stripAnsi(line: string) {
  return lastFrame(line).replace(ESCAPE, "");
}

export function parseAnsi(line: string): Segment[] {
  const input = lastFrame(line);
  const out: Segment[] = [];
  let style: Omit<Segment, "text"> = {};
  let last = 0;
  const push = (text: string) => {
    if (text) out.push({ text, ...style });
  };
  for (const match of input.matchAll(ESCAPE)) {
    push(input.slice(last, match.index));
    last = match.index + match[0].length;
    if (match[2] !== "m") continue;
    const codes = (match[1] || "0").split(";").map(Number);
    for (let i = 0; i < codes.length; i++) {
      const c = codes[i];
      if (c === 0) style = {};
      else if (c === 1) style = { ...style, bold: true };
      else if (c === 2) style = { ...style, dim: true };
      else if (c === 3) style = { ...style, italic: true };
      else if (c === 4) style = { ...style, underline: true };
      else if (c === 22) style = { ...style, bold: false, dim: false };
      else if (c === 23) style = { ...style, italic: false };
      else if (c === 24) style = { ...style, underline: false };
      else if ((c >= 30 && c <= 37) || (c >= 90 && c <= 97)) style = { ...style, fg: c };
      else if (c === 39) style = { ...style, fg: undefined };
      else if (c === 38 || c === 48) i += codes[i + 1] === 5 ? 2 : codes[i + 1] === 2 ? 4 : 0;
    }
  }
  push(input.slice(last));
  return out;
}
