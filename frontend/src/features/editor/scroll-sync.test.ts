import { describe, expect, it } from "vitest";
import { type Anchor, editorLineAt, previewScrollTop } from "./scroll-sync";

// Blocks at lines 0, 10 (a list item and its paragraph share the line) and 20.
const anchors: Anchor[] = [
  { line: 0, top: 16 },
  { line: 10, top: 100 },
  { line: 10, top: 104 },
  { line: 20, top: 900 }, // after a tall image
];
const pos = (line: number, ratio = 0.5) => ({ line, lineCount: 30, ratio });

describe("previewScrollTop", () => {
  it("lands on the block that starts at the editor's top line", () => {
    expect(previewScrollTop(anchors, pos(10), 1200, 2000)).toBe(100);
    expect(previewScrollTop(anchors, pos(20), 1200, 2000)).toBe(900);
  });

  it("interpolates inside a block", () => {
    expect(previewScrollTop(anchors, pos(15), 1200, 2000)).toBe(500);
    expect(previewScrollTop(anchors, pos(5), 1200, 2000)).toBe(58);
  });

  it("runs to the content's end after the last block", () => {
    expect(previewScrollTop(anchors, pos(25), 1200, 2000)).toBe(1050);
  });

  it("follows the ratio at both ends and without anchors", () => {
    expect(previewScrollTop(anchors, pos(0, 0), 1200, 800)).toBe(0);
    expect(previewScrollTop(anchors, pos(29, 1), 1200, 800)).toBe(800);
    expect(previewScrollTop([], pos(12, 0.25), 1200, 800)).toBe(200);
  });

  it("clamps to the scrollable range", () => {
    expect(previewScrollTop(anchors, pos(25), 1200, 600)).toBe(600);
    expect(previewScrollTop(anchors, pos(10), 1200, 0)).toBe(0);
  });
});

describe("editorLineAt", () => {
  it("lands on the line of the block at the preview's top", () => {
    expect(editorLineAt(anchors, 100, 1200, 30)).toBe(10);
    expect(editorLineAt(anchors, 900, 1200, 30)).toBe(20);
  });

  it("interpolates between blocks", () => {
    expect(editorLineAt(anchors, 502, 1200, 30)).toBe(15);
    expect(editorLineAt(anchors, 58, 1200, 30)).toBe(5);
    expect(editorLineAt(anchors, 1050, 1200, 30)).toBe(25);
  });

  it("inverts previewScrollTop", () => {
    for (const line of [3, 7.5, 12, 18, 22, 27]) {
      const top = previewScrollTop(anchors, pos(line), 1200, 2000);
      expect(editorLineAt(anchors, top, 1200, 30)).toBeCloseTo(line, 0);
    }
  });

  it("runs on the content height without anchors", () => {
    expect(editorLineAt([], 600, 1200, 30)).toBe(15);
  });
});
