import { describe, expect, it } from "vitest";
import {
  accessLabel,
  collectionAccessRows,
  compareAccess,
  parseAccess,
  unboundRoles,
} from "./access";

describe("accessLabel / parseAccess", () => {
  it.each([
    ["view", "View"],
    ["read", "Read"],
    ["write", "Write"],
    ["bogus", "View"],
  ])("%s → %s", (level, label) => {
    expect(accessLabel(level)).toBe(label);
  });

  it.each([
    ["write", "write"],
    ["read", "read"],
    ["view", "view"],
    ["", "view"],
    ["admin", "view"],
  ])("parses %j as %s", (v, want) => {
    expect(parseAccess(v)).toBe(want);
  });
});

describe("unboundRoles", () => {
  it("drops roles that already have a binding", () => {
    const roles = [
      { id: 1, name: "a" },
      { id: 2, name: "b" },
      { id: 3, name: "c" },
    ];
    expect(unboundRoles(roles, [{ role_id: 2, role_name: "b", access: "read" }])).toEqual([
      { id: 1, name: "a" },
      { id: 3, name: "c" },
    ]);
  });
});

describe("collectionAccessRows", () => {
  it("applies overrides over the project bindings", () => {
    const rows = collectionAccessRows(
      [
        { role_id: 1, role_name: "editors", access: "write" },
        { role_id: 2, role_name: "readers", access: "read" },
      ],
      [
        { role_id: 1, role_name: "editors", access: "view" },
        { role_id: 9, role_name: "stale", access: "write" },
      ],
    );
    expect(rows).toEqual([
      { role_id: 1, role_name: "editors", inherited: "write", override: "view", effective: "view" },
      { role_id: 2, role_name: "readers", inherited: "read", override: null, effective: "read" },
    ]);
  });
});

describe("compareAccess", () => {
  it.each([
    ["write", "view", -1],
    ["read", "read", 0],
    ["view", "write", 1],
  ] as const)("%s → %s = %d", (from, to, want) => {
    expect(compareAccess(from, to)).toBe(want);
  });
});
