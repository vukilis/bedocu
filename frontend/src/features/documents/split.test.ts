import { describe, expect, it } from "vitest";
import {
  activePane,
  editedSplitNote,
  hrefWithSearch,
  keepSplit,
  parseDocumentSearch,
  parseNoteHref,
  withEdit,
  withoutEdit,
  withoutSplit,
  withPane,
  withSplit,
} from "./split";

describe("parseDocumentSearch", () => {
  it.each([
    [{}, {}],
    [{ edit: "true" }, { edit: true }],
    [{ edit: 1 }, { edit: true }],
    [{ split: 12 }, { split: 12 }],
    [
      { split: "12", pane: "right" },
      { split: 12, pane: "right" },
    ],
    [{ split: 12, pane: "left" }, { split: 12 }],
    [{ pane: "right" }, {}],
    [{ split: 0 }, {}],
    [{ split: -3 }, {}],
    [{ split: 1.5 }, {}],
    [{ split: "abc" }, {}],
    [
      { edit: true, split: 4 },
      { edit: true, split: 4 },
    ],
    [{ present: 1 }, { present: "1" }],
    [{ present: "watch" }, { present: "watch" }],
    [{ present: "nope" }, {}],
  ])("%j → %j", (input, want) => {
    expect(parseDocumentSearch(input)).toEqual(want);
  });
});

describe("activePane", () => {
  it("is null without split or in the editor", () => {
    expect(activePane({})).toBeNull();
    expect(activePane({ split: 3, edit: true })).toBeNull();
  });
  it("is left by default and right when selected", () => {
    expect(activePane({ split: 3 })).toBe("left");
    expect(activePane({ split: 3, pane: "right" })).toBe("right");
  });
});

describe("search updates", () => {
  it("selects panes", () => {
    expect(withPane({ split: 3 }, "right")).toEqual({ split: 3, pane: "right" });
    expect(withPane({ split: 3, pane: "right" }, "left")).toEqual({ split: 3 });
  });
  it("opens a split on the right pane, leaving the editor", () => {
    expect(withSplit({ edit: true }, 7)).toEqual({ split: 7, pane: "right" });
    expect(withSplit({ split: 3 }, 7)).toEqual({ split: 7, pane: "right" });
  });
  it("closes the split", () => {
    expect(withoutSplit({ split: 3, pane: "right" })).toEqual({});
    expect(withoutSplit({ edit: true })).toEqual({ edit: true });
  });
  it("keeps the split across a navigation", () => {
    expect(keepSplit({ split: 3, pane: "right" })).toEqual({ split: 3, pane: "right" });
    expect(keepSplit({ split: 3 })).toEqual({ split: 3 });
    expect(keepSplit({})).toEqual({});
    expect(keepSplit({ split: 3, edit: true })).toEqual({ split: 3 });
    expect(keepSplit({ split: 3, pane: "right", edit: true })).toEqual({ split: 3, pane: "right" });
  });
});

describe("parseNoteHref", () => {
  it.each([
    ["/d/42", { kind: "id", id: 42, hash: "" }],
    ["/d/42#intro", { kind: "id", id: 42, hash: "#intro" }],
    ["/docs/proj/guide/plan", { kind: "path", splat: "proj/guide/plan", hash: "" }],
    ["/docs/proj/plan.md?x=1#a", { kind: "path", splat: "proj/plan.md", hash: "#a" }],
    ["/docs/proj/%C5%A1ta", { kind: "path", splat: "proj/šta", hash: "" }],
  ])("%s", (href, want) => {
    expect(parseNoteHref(href)).toEqual(want);
  });
  it.each([
    "/d/0",
    "/d/abc",
    "/docs/",
    "/docs/proj/plan?edit=true",
    "/d/4?edit=true",
    "/settings",
    "https://example.com/docs/a/b",
    "/docs/%E0%A4%A",
  ])("ignores %s", (href) => {
    expect(parseNoteHref(href)).toBeNull();
  });
});

describe("hrefWithSearch", () => {
  it.each([
    ["/docs/a/b", { split: 3 }, "/docs/a/b?split=3"],
    ["/docs/a/b#h", { split: 3 }, "/docs/a/b?split=3#h"],
    ["/d/5?x=1#h", { split: 3 }, "/d/5?x=1&split=3#h"],
    ["/docs/a/b?split=1", { split: 3 }, "/docs/a/b?split=3"],
  ])("%s + %j", (href, params, want) => {
    expect(hrefWithSearch(href, params)).toBe(want);
  });
});

describe("editing in split view", () => {
  it("opens the editor of a pane and keeps the split", () => {
    expect(withEdit({ split: 3, pane: "right" }, "left")).toEqual({ split: 3, edit: true });
    expect(withEdit({ split: 3 }, "right")).toEqual({ split: 3, pane: "right", edit: true });
  });
  it("leaves the editor back to split view", () => {
    expect(withoutEdit({ split: 3, pane: "right", edit: true })).toEqual({
      split: 3,
      pane: "right",
    });
    expect(activePane(withoutEdit({ split: 3, pane: "right", edit: true }))).toBe("right");
  });
  it("names the edited note", () => {
    expect(editedSplitNote({ split: 3, edit: true }, 9)).toBe(9);
    expect(editedSplitNote({ split: 3, pane: "right", edit: true }, 9)).toBe(3);
    expect(editedSplitNote({ split: 3, pane: "right" }, 9)).toBeNull();
    expect(editedSplitNote({ edit: true }, 9)).toBeNull();
  });
});
