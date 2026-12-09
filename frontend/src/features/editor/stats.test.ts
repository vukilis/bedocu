import { describe, expect, it } from "vitest";
import { documentStats } from "./stats";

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
