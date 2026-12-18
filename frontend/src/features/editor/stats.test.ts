import { describe, expect, it } from "vitest";
import { documentStats, selectionStats } from "./stats";

describe("documentStats", () => {
  it("is zero for an empty note", () => {
    expect(documentStats("")).toEqual({ words: 0, characters: 0, paragraphs: 0, minutes: 0 });
    expect(documentStats("\n\n  \n")).toEqual({
      words: 0,
      characters: 0,
      paragraphs: 0,
      minutes: 0,
    });
  });

  it("ignores Markdown syntax", () => {
    const s = documentStats("# Hello **world**\n\nSee [the docs](https://example.com/a-b).");
    expect(s.words).toBe(5);
    expect(s.characters).toBe("Hello world".length + "See the docs.".length);
    expect(s.paragraphs).toBe(2);
  });

  it("counts blocks, list items and code blocks as paragraphs", () => {
    const md = [
      "# Title",
      "First line",
      "same paragraph",
      "",
      "- one",
      "- [x] two",
      "",
      "```go",
      "x := 1",
      "",
      "y := 2",
      "```",
      "",
      "> quoted",
      "> more",
      "",
      "---",
      "",
      "| a | b |",
      "| - | - |",
      "| c | d |",
    ].join("\n");
    const s = documentStats(md);
    // Title, paragraph, 2 items, code block, quote, table.
    expect(s.paragraphs).toBe(7);
    expect(s.words).toBe(1 + 4 + 2 + 4 + 2 + 4);
  });

  it("counts Serbian words and contractions as one word", () => {
    expect(documentStats("Ćao, đaci! Don't use e-mail.").words).toBe(5);
  });

  it("counts surrogate pairs once", () => {
    expect(documentStats("a 🙂").characters).toBe(3);
  });

  it("rounds reading time, at least one minute", () => {
    expect(documentStats("word").minutes).toBe(1);
    expect(documentStats(Array(660).fill("word").join(" ")).minutes).toBe(3);
  });
});

describe("selectionStats", () => {
  it("is zero for empty selections", () => {
    expect(selectionStats([])).toEqual({ words: 0, characters: 0 });
    expect(selectionStats(["", ""])).toEqual({ words: 0, characters: 0 });
  });

  it("counts words split on Unicode whitespace and code points", () => {
    expect(selectionStats(["Ćao  đaci,\u00a0**svi**\n"])).toEqual({ words: 3, characters: 19 });
    expect(selectionStats(["a 🙂"])).toEqual({ words: 2, characters: 3 });
  });

  it("sums across selections", () => {
    expect(selectionStats(["one two", "three"])).toEqual({ words: 3, characters: 12 });
  });
});
