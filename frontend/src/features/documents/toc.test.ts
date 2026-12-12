import { describe, expect, it } from "vitest";
import { headingIds, headingSlug, TOC_MIN_ITEMS, tocItems, tocPosition } from "./toc";

describe("headingSlug", () => {
  it.each([
    ["Install", "install"],
    ["Šta je novo?", "sta-je-novo"],
    ["Đorđe & Ćuprija", "dorde-cuprija"],
    ["  API v2 / REST  ", "api-v2-rest"],
    ["Привет мир", "привет-мир"],
    ["???", "section"],
    ["", "section"],
  ])("%s → %s", (text, want) => {
    expect(headingSlug(text)).toBe(want);
  });
});

describe("headingIds", () => {
  it("dedupes repeats with -2, -3", () => {
    expect(headingIds(["Setup", "Usage", "Setup", "Setup"])).toEqual([
      "setup",
      "usage",
      "setup-2",
      "setup-3",
    ]);
  });
  it("never reuses an id a heading already took", () => {
    expect(headingIds(["Setup 2", "Setup", "Setup"])).toEqual(["setup-2", "setup", "setup-3"]);
  });
});

const h = (level: number, text: string) => ({ level, text, id: headingSlug(text) });

describe("tocItems", () => {
  it("lists h2–h4 with depth from the shallowest", () => {
    const items = tocItems([h(2, "A"), h(3, "B"), h(4, "C"), h(5, "D"), h(6, "E")]);
    expect(items.map((i) => [i.text, i.depth])).toEqual([
      ["A", 0],
      ["B", 1],
      ["C", 2],
    ]);
  });
  it("includes h1 when the note uses it", () => {
    const items = tocItems([h(1, "Intro"), h(2, "A"), h(1, "Usage"), h(4, "Deep")]);
    expect(items.map((i) => [i.text, i.depth])).toEqual([
      ["Intro", 0],
      ["A", 1],
      ["Usage", 0],
      ["Deep", 3],
    ]);
  });
  it("depth starts at the shallowest listed level", () => {
    expect(tocItems([h(3, "A"), h(3, "B"), h(4, "C")]).map((i) => i.depth)).toEqual([0, 0, 1]);
  });
  it(`is empty below ${TOC_MIN_ITEMS} headings`, () => {
    expect(tocItems([h(2, "A"), h(5, "C")])).toEqual([]);
    expect(tocItems([h(2, "A"), h(2, " "), h(6, "C")])).toEqual([]);
  });
  it("lists two headings", () => {
    expect(TOC_MIN_ITEMS).toBe(2);
    expect(tocItems([h(2, "A"), h(3, "B")]).map((i) => i.text)).toEqual(["A", "B"]);
  });
});

describe("tocPosition", () => {
  it.each([
    ["left", "left"],
    ["off", "off"],
    ["right", "right"],
    [undefined, "right"],
    ["top", "right"],
  ])("%s → %s", (v, want) => {
    expect(tocPosition(v)).toBe(want);
  });
});
