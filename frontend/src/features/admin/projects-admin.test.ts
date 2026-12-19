import { describe, expect, it } from "vitest";
import type { AdminProject } from "@/lib/api/types";
import {
  deleteBlockers,
  filterAdminProjects,
  isEmptyProject,
  memberSource,
  NO_PROJECT_FILTER,
  projectOwners,
  sourceLabel,
  storageParts,
} from "./projects-admin";

function project(over: Partial<AdminProject>): AdminProject {
  return {
    id: 1,
    name: "Docs",
    slug: "docs",
    owner_id: 1,
    owner_username: "admin",
    icon: "",
    color: "",
    owned: false,
    shared: false,
    can_read: true,
    can_write: true,
    can_read_any: true,
    can_write_any: true,
    can_manage: true,
    can_rename: true,
    document_count: 0,
    size_bytes: 0,
    collections_count: 0,
    archived_count: 0,
    attachments_count: 0,
    last_change_at: 0,
    shared_with: [],
    ...over,
  };
}

const rows = [
  project({
    id: 1,
    name: "beta",
    slug: "beta",
    owner_id: 2,
    owner_username: "alice",
    document_count: 2,
  }),
  project({
    id: 2,
    name: "Alpha",
    slug: "alpha",
    shared_with: [{ kind: "role", id: 3, name: "Team", access: "read" }],
  }),
  project({
    id: 3,
    name: "Gamma",
    slug: "gamma-2",
    owner_id: 2,
    owner_username: "alice",
    archived_count: 1,
  }),
];

describe("filterAdminProjects", () => {
  it.each([
    ["no filter, sorted by name", NO_PROJECT_FILTER, [2, 1, 3]],
    ["name", { ...NO_PROJECT_FILTER, q: "ALP" }, [2]],
    ["slug", { ...NO_PROJECT_FILTER, q: "gamma-2" }, [3]],
    ["owner username", { ...NO_PROJECT_FILTER, q: "alice" }, [1, 3]],
    ["owner", { ...NO_PROJECT_FILTER, owner: 1 }, [2]],
    ["shared", { ...NO_PROJECT_FILTER, shared: "shared" as const }, [2]],
    ["private", { ...NO_PROJECT_FILTER, shared: "private" as const }, [1, 3]],
    ["empty", { ...NO_PROJECT_FILTER, empty: "empty" as const }, [2]],
    ["with content", { ...NO_PROJECT_FILTER, empty: "content" as const }, [1, 3]],
  ])("%s", (_, f, ids) => {
    expect(filterAdminProjects(rows, f).map((p) => p.id)).toEqual(ids);
  });
});

describe("projectOwners", () => {
  it("lists each owner once, by name", () => {
    expect(projectOwners(rows)).toEqual([
      { id: 1, username: "admin" },
      { id: 2, username: "alice" },
    ]);
  });
});

describe("delete blockers", () => {
  it.each([
    [{ document_count: 0, archived_count: 0, attachments_count: 0 }, "", true],
    [{ document_count: 1, archived_count: 0, attachments_count: 0 }, "1 note", false],
    [
      { document_count: 2, archived_count: 1, attachments_count: 3 },
      "2 notes, 1 archived note, 3 attachments",
      false,
    ],
  ])("%o", (p, text, empty) => {
    expect(deleteBlockers(p)).toBe(text);
    expect(isEmptyProject(p)).toBe(empty);
  });
});

describe("sourceLabel", () => {
  it.each([
    [{ kind: "admin" as const, name: "", level: "full" as const, override: false }, "Admin"],
    [{ kind: "owner" as const, name: "", level: "full" as const, override: false }, "Owner"],
    [
      { kind: "role" as const, id: 3, name: "Team", level: "view" as const, override: false },
      "Role Team · view",
    ],
    [
      { kind: "group" as const, id: 4, name: "Ops", level: "read" as const, override: true },
      "Group Ops · read (collection entry)",
    ],
  ])("%o", (s, want) => {
    expect(sourceLabel(s)).toBe(want);
  });
});

describe("memberSource", () => {
  it.each([
    [{ source: "", source_name: "" }, "Admin"],
    [{ source: "sso:3", source_name: "Corp" }, "Corp"],
    [{ source: "sso:9", source_name: "" }, "SSO"],
  ])("%o", (m, label) => {
    expect(memberSource(m).label).toBe(label);
  });
});

describe("storageParts", () => {
  it("adds up and computes shares", () => {
    const { total, parts } = storageParts({
      notes: 50,
      attachments: 25,
      archive: 0,
      database: 25,
      data: 0,
    });
    expect(total).toBe(100);
    expect(parts.map((p) => [p.key, p.percent])).toEqual([
      ["notes", 50],
      ["attachments", 25],
      ["archive", 0],
      ["database", 25],
      ["data", 0],
    ]);
  });
  it("handles an empty instance", () => {
    expect(
      storageParts({ notes: 0, attachments: 0, archive: 0, database: 0, data: 0 }).parts[0]
        ?.percent,
    ).toBe(0);
  });
});
