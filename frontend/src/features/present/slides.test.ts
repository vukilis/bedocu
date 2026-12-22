import { describe, expect, it } from "vitest";
import { clampSlide, slideScale, splitSlides } from "./slides";

describe("splitSlides", () => {
  it.each([
    ["", []],
    ["just text", ["just text"]],
    ["# One\ntext\n# Two\nmore", ["# One\ntext", "# Two\nmore"]],
    ["intro\n\n## A\na\n\n### sub\nb", ["intro", "## A\na\n\n### sub\nb"]],
    ["a\n\n---\n\nb", ["a", "b"]],
    // A break directly before a heading is one cut.
    ["a\n\n---\n\n# B\nb", ["a", "# B\nb"]],
    ["---\n# A\n---\n---\nb", ["# A", "b"]],
    // Setext: `---` under text makes an h2, which starts a slide.
    ["a\n\nTitle\n---\nbody", ["a", "Title\n---\nbody"]],
    // Inside a fence nothing is cut.
    ["# A\n```\n# not\n---\n```\n# B", ["# A\n```\n# not\n---\n```", "# B"]],
    // Nested headings and breaks don't cut.
    ["- # in list\n- x\n\n> # quoted", ["- # in list\n- x\n\n> # quoted"]],
    ["a\n***\nb\n___\nc", ["a", "b", "c"]],
  ])("%j", (src, want) => {
    expect(splitSlides(src)).toEqual(want);
  });
});

describe("clampSlide", () => {
  it("keeps the index in range", () => {
    expect(clampSlide(-1, 3)).toBe(0);
    expect(clampSlide(5, 3)).toBe(2);
    expect(clampSlide(1, 3)).toBe(1);
    expect(clampSlide(2, 0)).toBe(0);
  });
});

describe("slideScale", () => {
  it("shrinks the slide text on smaller and shorter screens", () => {
    expect(slideScale(390, 844)).toBe(1.05);
    expect(slideScale(800, 1000)).toBe(1.3);
    expect(slideScale(1400, 900)).toBe(1.6);
    expect(slideScale(844, 390)).toBe(1.1);
  });
});
