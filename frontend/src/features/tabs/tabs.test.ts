import { describe, expect, it } from "vitest";
import { pinnedTabs, tabsMode } from "./options";
import {
  addTab,
  closable,
  EMPTY_TABS,
  leaveTabs,
  MAX_TABS,
  moveTab,
  neighbor,
  parseTabs,
  removeTabs,
  setPinned,
  setProject,
  stepTab,
  syncTab,
  type TabsState,
} from "./tabs";

/** Tabs from ids; a negative id is a pinned tab. */
function state(ids: number[], active: number | null = null): TabsState {
  return {
    tabs: ids.map((n, i) => ({
      id: Math.abs(n),
      used: i + 1,
      ...(n < 0 ? { pinned: true as const } : {}),
    })),
    active,
  };
}
const ids = (s: TabsState) => s.tabs.map((t) => (t.pinned ? -t.id : t.id));

describe("syncTab", () => {
  it("opens the first tab", () => {
    const s = syncTab(EMPTY_TABS, { id: 5 });
    expect(ids(s)).toEqual([5]);
    expect(s.active).toBe(5);
  });
  it("replaces the active tab's note", () => {
    const s = syncTab(state([1, 2, 3], 2), { id: 9 });
    expect(ids(s)).toEqual([1, 9, 3]);
    expect(s.active).toBe(9);
  });
  it("activates the tab a note already has", () => {
    const s = syncTab(state([1, 2, 3], 1), { id: 3 });
    expect(ids(s)).toEqual([1, 2, 3]);
    expect(s.active).toBe(3);
  });
  it("keeps a pinned tab and opens a new one after the pinned group", () => {
    expect(ids(syncTab(state([-1, -2, 3], 1), { id: 9 }))).toEqual([-1, -2, 9, 3]);
  });
  it("opens a new tab when no note was on screen", () => {
    expect(ids(syncTab(state([1, 2]), { id: 9 }))).toEqual([1, 2, 9]);
  });
  it("remembers split view and forgets a closed one", () => {
    const s = syncTab(state([1], 1), { id: 1, split: 7, pane: "right" });
    expect(s.tabs[0]).toMatchObject({ id: 1, split: 7, pane: "right" });
    const closed = syncTab(s, { id: 1 });
    expect(closed.tabs[0]).not.toHaveProperty("split");
    expect(closed.tabs[0]).not.toHaveProperty("pane");
  });
  it("returns the same state when nothing changed", () => {
    const s = state([1, 2], 2);
    expect(syncTab(s, { id: 2 })).toBe(s);
  });
  it("drops the least recently used unpinned tab above the limit", () => {
    const many = state([-1, ...Array.from({ length: MAX_TABS - 1 }, (_, i) => i + 2)]);
    const s = syncTab(many, { id: 99 });
    expect(s.tabs).toHaveLength(MAX_TABS);
    expect(ids(s).slice(0, 2)).toEqual([-1, 3]);
    expect(ids(s).at(-1)).toBe(99);
  });
});

describe("addTab", () => {
  it("adds in the background next to the active tab", () => {
    const s = addTab(state([1, 2], 1), { id: 9 });
    expect(ids(s)).toEqual([1, 9, 2]);
    expect(s.active).toBe(1);
  });
  it("keeps an existing tab", () => {
    const s = state([1, 2], 1);
    expect(addTab(s, { id: 2 })).toBe(s);
  });
  it("puts a reopened pinned tab in the pinned group", () => {
    expect(ids(addTab(state([-1, 2], 2), { id: 3, pinned: true }))).toEqual([-1, -3, 2]);
  });
});

describe("closing", () => {
  it.each([
    [2, [2], 3],
    [3, [3], 2],
    [2, [1, 2, 3], null],
    [1, [1, 2], 3],
  ])("active %i, closing %j shows %j", (active, close, want) => {
    expect(neighbor(state([1, 2, 3], active), close)?.id ?? null).toBe(want);
  });
  it("clears the active tab only when it is closed", () => {
    expect(removeTabs(state([1, 2], 1), [2]).active).toBe(1);
    expect(removeTabs(state([1, 2], 1), [1]).active).toBeNull();
  });
  it("never offers pinned tabs", () => {
    const s = state([-1, 2, 3, 4], 3);
    expect(closable(s, "others", 3)).toEqual([2, 4]);
    expect(closable(s, "right", 3)).toEqual([4]);
    expect(closable(s, "right", 1)).toEqual([2, 3, 4]);
    expect(closable(s, "all", 3)).toEqual([2, 3, 4]);
  });
});

describe("stepTab", () => {
  it("wraps around and starts at an end off the notes", () => {
    expect(stepTab(state([1, 2, 3], 3), 1)?.id).toBe(1);
    expect(stepTab(state([1, 2, 3], 1), -1)?.id).toBe(3);
    expect(stepTab(state([1, 2, 3]), 1)?.id).toBe(1);
    expect(stepTab(state([1, 2, 3]), -1)?.id).toBe(3);
    expect(stepTab(EMPTY_TABS, 1)).toBeNull();
  });
});

describe("pinning and order", () => {
  it("pins last in the group and unpins first of the others", () => {
    const pinned = setPinned(state([-1, 2, 3]), 3, true);
    expect(ids(pinned)).toEqual([-1, -3, 2]);
    expect(ids(setPinned(pinned, 1, false))).toEqual([-3, 1, 2]);
  });
  it("reorders within the tab's own group", () => {
    const s = state([-1, -2, 3, 4]);
    expect(ids(moveTab(s, 4, 0))).toEqual([-1, -2, 4, 3]);
    expect(ids(moveTab(s, 1, 3))).toEqual([-2, -1, 3, 4]);
    expect(moveTab(s, 3, 2)).toBe(s);
  });
});

it("leaveTabs keeps the tabs", () => {
  expect(ids(leaveTabs(state([1, 2], 1)))).toEqual([1, 2]);
  expect(leaveTabs(state([1], 1)).active).toBeNull();
});

it("setProject changes only a different project", () => {
  const s = setProject(state([1]), 1, 4);
  expect(s.tabs[0]?.pid).toBe(4);
  expect(setProject(s, 1, 4)).toBe(s);
});

it.each([
  ["icon", "icon"],
  ["full", "full"],
  ["tiny", "short"],
  [undefined, "short"],
])("pinnedTabs(%j) is %s", (v, want) => {
  expect(pinnedTabs(v)).toBe(want);
});

it.each([
  ["normal", "normal"],
  ["compact", "compact"],
  ["tiny", "normal"],
  [undefined, "normal"],
])("tabsMode(%j) is %s", (v, want) => {
  expect(tabsMode(v)).toBe(want);
});

describe("parseTabs", () => {
  it("drops malformed and repeated entries and puts pinned ones first", () => {
    const tabs = parseTabs([
      { id: 1, used: 2, split: 4, pane: "right" },
      { id: 1 },
      { id: "2" },
      null,
      { id: 3, pinned: true, pane: "right" },
    ]);
    expect(tabs).toEqual([
      { id: 3, used: 1, pinned: true },
      { id: 1, used: 2, split: 4, pane: "right" },
    ]);
    expect(parseTabs({})).toEqual([]);
  });
});
