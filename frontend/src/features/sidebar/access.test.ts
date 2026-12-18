import { describe, expect, it } from "vitest";
import {
  accessLabel,
  collectionAccessRows,
  collectionEntries,
  compareAccess,
  parseAccess,
  parseAclAccess,
  projectEntries,
  roleEntry,
  subjectKey,
  unboundRoles,
  withoutEntries,
} from "./access";

describe("accessLabel / parseAccess", () => {
  it.each([
    ["view", "View"],
    ["read", "Read"],
    ["write", "Write"],
    ["manage", "Manage"],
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
  it("applies overrides over the project entries, per subject", () => {
    const rows = collectionAccessRows(
      [
        roleEntry({ role_id: 1, role_name: "editors", access: "write" }),
        { kind: "user", id: 1, name: "Ana", detail: "@ana", access: "read" },
      ],
      [
        roleEntry({ role_id: 9, role_name: "stale", access: "write" }),
        { kind: "user", id: 1, name: "Ana", detail: "@ana", access: "manage" },
      ],
    );
    expect(rows).toEqual([
      {
        kind: "role",
        id: 1,
        name: "editors",
        access: "write",
        inherited: "write",
        override: null,
        effective: "write",
      },
      {
        kind: "user",
        id: 1,
        name: "Ana",
        detail: "@ana",
        access: "read",
        inherited: "read",
        override: "manage",
        effective: "manage",
      },
    ]);
  });
});

describe("parseAclAccess", () => {
  it.each([
    ["manage", "manage"],
    ["write", "write"],
    ["bogus", "view"],
  ])("parses %j as %s", (v, want) => {
    expect(parseAclAccess(v)).toBe(want);
  });

  it("keeps manage out of role levels", () => {
    expect(parseAccess("manage")).toBe("view");
  });
});

describe("projectEntries / collectionEntries", () => {
  it("lists roles, then groups, then users, each by name", () => {
    const entries = projectEntries({
      bindings: [
        { role_id: 2, role_name: "readers", access: "read" },
        { role_id: 1, role_name: "Editors", access: "write" },
      ],
      roles: [],
      users: [{ user_id: 5, username: "zed", display_name: "", access: "manage" }],
      groups: [{ group_id: 3, group_name: "ops", access: "view" }],
    });
    expect(entries.map(subjectKey)).toEqual(["role:1", "role:2", "group:3", "user:5"]);
    expect(entries[3]).toMatchObject({ name: "zed", detail: "@zed", access: "manage" });
  });

  it("tolerates an answer without user and group entries", () => {
    const c = collectionEntries({
      inherited: [{ role_id: 1, role_name: "a", access: "read" }],
      overrides: [],
      roles: [],
    } as unknown as Parameters<typeof collectionEntries>[0]);
    expect(c.inherited.map(subjectKey)).toEqual(["role:1"]);
    expect(c.overrides).toEqual([]);
  });
});

describe("withoutEntries", () => {
  it("drops subjects that have an entry, matching kind and id", () => {
    const got = withoutEntries(
      [
        { kind: "user" as const, id: 1 },
        { kind: "group" as const, id: 1 },
        { kind: "user" as const, id: 2 },
      ],
      [{ kind: "user", id: 1 }],
    );
    expect(got).toEqual([
      { kind: "group", id: 1 },
      { kind: "user", id: 2 },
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
