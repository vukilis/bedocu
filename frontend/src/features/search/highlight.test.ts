import { describe, expect, it } from "vitest";
import { foldWord, highlightTitle, queryTerms } from "./highlight";

describe("foldWord", () => {
  it("drops diacritics and folds đ", () => {
    expect(foldWord("ĆevapČići")).toBe("cevapcici");
    expect(foldWord("Đorđe")).toBe("dorde");
    expect(foldWord("Šljivovica")).toBe("sljivovica");
  });
});

describe("queryTerms", () => {
  it("splits on non-word characters and caps the count", () => {
    expect(queryTerms("api-docs, v2!")).toEqual(["api", "docs", "v2"]);
    expect(queryTerms("a b c d e f g h i j")).toHaveLength(8);
    expect(queryTerms("  ")).toEqual([]);
  });
});

describe("highlightTitle", () => {
  it("marks whole words matching a term prefix, diacritics optional", () => {
    expect(highlightTitle("Rođendan kod Đorđa", "dor")).toEqual([
      { text: "Rođendan kod ", match: false },
      { text: "Đorđa", match: true },
    ]);
    expect(highlightTitle("API documentation", "api doc")).toEqual([
      { text: "API", match: true },
      { text: " ", match: false },
      { text: "documentation", match: true },
    ]);
    expect(highlightTitle("Setup (v2)", "setup v2")).toEqual([
      { text: "Setup", match: true },
      { text: " (", match: false },
      { text: "v2", match: true },
      { text: ")", match: false },
    ]);
  });

  it("returns the title unmarked when nothing matches", () => {
    expect(highlightTitle("Hrana", "api")).toEqual([{ text: "Hrana", match: false }]);
    expect(highlightTitle("Hrana", "")).toEqual([{ text: "Hrana", match: false }]);
    expect(highlightTitle("", "api")).toEqual([]);
  });

  it("does not match inside a word", () => {
    expect(highlightTitle("Rapid", "api")).toEqual([{ text: "Rapid", match: false }]);
  });
});
