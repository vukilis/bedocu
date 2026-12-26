import { describe, expect, it } from "vitest";
import {
  applyFormat,
  type FormatAction,
  insertParagraph,
  type TextState,
  toggleLinePrefix,
} from "./format";

/** Builds a state from text with [ and ] marking the selection (or | for a caret). */
function st(marked: string): TextState {
  const caret = marked.indexOf("|");
  if (caret >= 0) return { text: marked.replace("|", ""), start: caret, end: caret };
  const start = marked.indexOf("[[");
  const end = marked.indexOf("]]") - 2;
  return { text: marked.replace("[[", "").replace("]]", ""), start, end };
}

function show(s: TextState): string {
  if (s.start === s.end) return `${s.text.slice(0, s.start)}|${s.text.slice(s.start)}`;
  return `${s.text.slice(0, s.start)}[[${s.text.slice(s.start, s.end)}]]${s.text.slice(s.end)}`;
}

describe("applyFormat", () => {
  it.each<[FormatAction, string, string]>([
    ["bold", "a [[word]] b", "a **[[word]]** b"],
    ["bold", "a **[[word]]** b", "a [[word]] b"],
    ["bold", "a [[**word**]] b", "a [[word]] b"],
    ["bold", "a | b", "a **[[bold text]]** b"],
    ["italic", "[[x]]", "_[[x]]_"],
    ["strike", "[[x]]", "~~[[x]]~~"],
    ["code", "[[x]]", "`[[x]]`"],
    ["link", "see [[docs]]", "see [docs]([[url]])"],
    ["link", "[[https://x.dev]]", "[|](https://x.dev)"],
    ["image", "|", "![alt text]([[url]])"],
    ["h2", "Title|", "## Title|"],
    ["h2", "## Title|", "Title|"],
    ["h1", "### Title|", "# Title|"],
    ["quote", "[[a\nb]]", "[[> a\n> b]]"],
    ["quote", "[[> a\n> b]]", "[[a\nb]]"],
    ["bullet", "[[a\n\nb]]", "[[- a\n\n- b]]"],
    ["numbered", "[[- a\n- b]]", "[[1. a\n2. b]]"],
    ["task", "  - a|", "  - [ ] a|"],
    ["bullet", "- [ ] a|", "- a|"],
    ["codeblock", "x [[let a]] y", "x \n```|\nlet a\n```\n y"],
    ["hr", "text|", "text\n\n---|"],
    ["table", "|", "| [[Column 1]] | Column 2 |\n| -------- | -------- |\n| Cell     | Cell     |"],
  ])("%s: %j → %j", (action, input, want) => {
    expect(show(applyFormat(st(input), action))).toBe(want);
  });

  it("selection ending at a line start excludes that line", () => {
    const s = { text: "a\nb\nc", start: 0, end: 2 };
    expect(applyFormat(s, "quote").text).toBe("> a\nb\nc");
  });
});

describe("toggleLinePrefix", () => {
  it("toggles when every non-empty line has the marker", () => {
    expect(toggleLinePrefix(["- a", "", "- b"], "bullet")).toEqual(["a", "", "b"]);
    expect(toggleLinePrefix(["- a", "b"], "bullet")).toEqual(["- a", "- b"]);
  });
});

describe("insertParagraph", () => {
  it.each([
    ["|", "URL|"],
    ["text|", "text\n\nURL|"],
    ["te|xt\nmore", "text\n\nURL|\n\nmore"],
    ["text\n|\nmore", "text\n\nURL|\n\nmore"],
    ["text\n\n|\n\nmore", "text\n\nURL|\n\nmore"],
    ["text\n  |", "text\n\nURL|"],
    ["[[a\nb]]\nc\n", "a\nb\n\nURL|\n\nc\n"],
    ["text|\n", "text\n\nURL|\n"],
    ["\n|\ntext", "\nURL|\n\ntext"],
  ])("%j → %j", (input, want) => {
    expect(show(insertParagraph(st(input), "URL"))).toBe(want);
  });
});
