import { describe, expect, it } from "vitest";
import { parentIndex, type TreeKeyItem, treeKeyAction } from "./tree-keys";

// Project root contents:
// 0 Guides (open)
// 1   api (closed)
// 2   Intro
// 3 Notes (closed)
// 4 Readme
const items: TreeKeyItem[] = [
  { level: 1, expanded: true, label: "Guides" },
  { level: 2, expanded: false, label: "api" },
  { level: 2, expanded: null, label: "Intro" },
  { level: 1, expanded: false, label: "Notes" },
  { level: 1, expanded: null, label: "Readme" },
];

describe("treeKeyAction", () => {
  it.each([
    ["ArrowDown", 0, { type: "focus", index: 1 }],
    ["ArrowDown", 4, null],
    ["ArrowUp", 2, { type: "focus", index: 1 }],
    ["ArrowUp", 0, null],
    ["Home", 3, { type: "focus", index: 0 }],
    ["Home", 0, null],
    ["End", 1, { type: "focus", index: 4 }],
    ["End", 4, null],
    // Right: expand a closed parent, enter an open one, nothing on a leaf.
    ["ArrowRight", 3, { type: "toggle", index: 3 }],
    ["ArrowRight", 0, { type: "focus", index: 1 }],
    ["ArrowRight", 2, null],
    // Left: collapse an open parent, else go to the parent, nothing at the top.
    ["ArrowLeft", 0, { type: "toggle", index: 0 }],
    ["ArrowLeft", 1, { type: "focus", index: 0 }],
    ["ArrowLeft", 2, { type: "focus", index: 0 }],
    ["ArrowLeft", 4, null],
    // Type-ahead wraps around and ignores case.
    ["r", 0, { type: "focus", index: 4 }],
    ["G", 2, { type: "focus", index: 0 }],
    ["x", 0, null],
    // Native keys stay native.
    ["Enter", 0, null],
    [" ", 0, null],
    ["Tab", 0, null],
  ] as const)("%s on %i", (key, index, want) => {
    expect(treeKeyAction(items, index, key)).toEqual(want);
  });

  it("does nothing on an open parent without visible children", () => {
    const open: TreeKeyItem[] = [
      { level: 1, expanded: true, label: "Empty" },
      { level: 1, expanded: null, label: "Next" },
    ];
    expect(treeKeyAction(open, 0, "ArrowRight")).toBeNull();
  });

  it("ignores an index outside the list", () => {
    expect(treeKeyAction(items, 9, "ArrowDown")).toBeNull();
  });
});

describe("parentIndex", () => {
  it("finds the closest shallower item above", () => {
    expect(parentIndex(items, 2)).toBe(0);
    expect(parentIndex(items, 3)).toBeNull();
  });
});
