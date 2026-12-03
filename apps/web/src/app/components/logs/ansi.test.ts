import { expect, test } from "bun:test";
import { parseAnsi, stripAnsi } from "./ansi";

test("parses colours, resets and extended codes", () => {
  expect(parseAnsi("\x1b[1;31merror\x1b[0m: \x1b[38;5;208mwarn\x1b[39m done")).toEqual([
    { text: "error", bold: true, fg: 31 },
    { text: ": " },
    { text: "warn" },
    { text: " done", fg: undefined },
  ]);
});

test("keeps only the last carriage-return frame and drops other escapes", () => {
  expect(stripAnsi("10%\r50%\r\x1b[2K100%\r\n")).toBe("100%");
  expect(stripAnsi("\x1b]0;title\x07plain")).toBe("plain");
});
