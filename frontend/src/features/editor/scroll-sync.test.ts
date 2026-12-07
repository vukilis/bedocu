import { describe, expect, it } from "vitest";
import { type Anchor, previewScrollTop } from "./scroll-sync";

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
