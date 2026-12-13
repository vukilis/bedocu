import { describe, expect, it } from "vitest";
import {
  formatStartView,
  parseLastNote,
  parseStartView,
  recentProjectId,
  redirectDocId,
  resetFirstLanding,
  type StartTarget,
  takeFirstLanding,
} from "./start-view";

describe("parseStartView", () => {
  it.each<[string | undefined | null, StartTarget]>([
    [undefined, { kind: "home" }],
    [null, { kind: "home" }],
    ["", { kind: "home" }],
    ["home", { kind: "home" }],
    ["last", { kind: "last" }],
    ["search", { kind: "search" }],
    ["recent", { kind: "recent" }],
    ["project:12", { kind: "project", id: 12 }],
    ["document:7", { kind: "document", id: 7 }],
    ["project:0", { kind: "home" }],
    ["project:-1", { kind: "home" }],
    ["project:01", { kind: "home" }],
    ["project:", { kind: "home" }],
    ["document:1.5", { kind: "home" }],
    ["folder:3", { kind: "home" }],
    ["HOME", { kind: "home" }],
    ["project:99999999999999999999", { kind: "home" }],
  ])("%j", (input, want) => {
    expect(parseStartView(input)).toEqual(want);
  });

  it.each(["home", "last", "search", "recent", "project:3", "document:42"])(
    "round-trips %s",
    (v) => {
      expect(formatStartView(parseStartView(v))).toBe(v);
    },
  );
});

describe("redirectDocId", () => {
  it.each<[StartTarget, number | undefined, number | undefined]>([
    [{ kind: "document", id: 4 }, 9, 4],
    [{ kind: "last" }, 9, 9],
    [{ kind: "last" }, undefined, undefined],
    [{ kind: "home" }, 9, undefined],
    [{ kind: "search" }, 9, undefined],
    [{ kind: "project", id: 2 }, 9, undefined],
  ])("%j, last %j -> %j", (t, last, want) => {
    expect(redirectDocId(t, last)).toBe(want);
  });
});

describe("recentProjectId", () => {
  it.each<[StartTarget, number | undefined]>([
    [{ kind: "recent" }, 0],
    [{ kind: "project", id: 5 }, 5],
    [{ kind: "home" }, undefined],
    [{ kind: "last" }, undefined],
    [{ kind: "document", id: 1 }, undefined],
  ])("%j -> %j", (t, want) => {
    expect(recentProjectId(t)).toBe(want);
  });
});

describe("parseLastNote", () => {
  it.each<[unknown, number | undefined]>([
    [3, 3],
    [0, undefined],
    [-2, undefined],
    [1.5, undefined],
    [null, undefined],
    [undefined, undefined],
    [{ id: 3 }, undefined],
  ])("%j -> %j", (v, want) => {
    expect(parseLastNote(v)).toBe(want);
  });
});

describe("takeFirstLanding", () => {
  it("is true once per page load", () => {
    resetFirstLanding();
    expect(takeFirstLanding()).toBe(true);
    expect(takeFirstLanding()).toBe(false);
  });
});
