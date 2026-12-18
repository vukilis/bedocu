import { describe, expect, it } from "vitest";
import type { Template } from "@/lib/api/types";
import {
  collectionAccess,
  collectionsProject,
  filterByName,
  filterTemplatesByScope,
  isStaleProject,
  projectAccess,
  scopeProjectId,
  templateScopes,
} from "./managers";

const flags = {
  owned: false,
  can_rename: false,
  can_manage: false,
  can_write: false,
  can_read: false,
};

describe("projectAccess", () => {
  it.each([
    [
      {
        ...flags,
        owned: true,
        can_rename: true,
        can_manage: true,
        can_write: true,
        can_read: true,
      },
      "Owner",
    ],
    [{ ...flags, can_rename: true, can_manage: true, can_write: true, can_read: true }, "Admin"],
    [{ ...flags, can_manage: true, can_write: true, can_read: true }, "Manage"],
    [{ ...flags, can_write: true, can_read: true }, "Write"],
    [{ ...flags, can_read: true }, "Read"],
    [flags, "View"],
  ])("%o → %s", (p, want) => expect(projectAccess(p)).toBe(want));
});

describe("collectionAccess", () => {
  it("ranks manage over write over read over view", () => {
    const c = { can_manage: false, can_write: false, can_read: false };
    expect(collectionAccess({ ...c, can_manage: true, can_write: true, can_read: true })).toBe(
      "Manage",
    );
    expect(collectionAccess({ ...c, can_write: true, can_read: true })).toBe("Write");
    expect(collectionAccess({ ...c, can_read: true })).toBe("Read");
    expect(collectionAccess(c)).toBe("View");
  });
});

describe("filterByName", () => {
  const list = [{ name: "beta" }, { name: "Alpha docs" }, { name: "Đorđe" }];
  const names = (q: string) => filterByName(list, q).map((x) => x.name);
  it("sorts by name for an empty query", () =>
    expect(names(" ")).toEqual(["Alpha docs", "beta", "Đorđe"]));
  it("matches every word, case-insensitively", () => {
    expect(names("DOCS al")).toEqual(["Alpha docs"]);
    expect(names("docs beta")).toEqual([]);
  });
  it("matches đ as d", () => expect(names("dorde")).toEqual(["Đorđe"]));
});

describe("collectionsProject", () => {
  const projects = [
    { id: 1, can_write: false },
    { id: 2, can_write: true },
    { id: 3, can_write: true },
  ];
  it("keeps a visible requested project", () => expect(collectionsProject(projects, 1)).toBe(1));
  it("falls back to the first writable one", () => {
    expect(collectionsProject(projects, undefined)).toBe(2);
    expect(collectionsProject(projects, 99)).toBe(2);
  });
  it("falls back to the first visible one", () =>
    expect(collectionsProject([{ id: 4, can_write: false }], undefined)).toBe(4));
  it("is null without projects", () => expect(collectionsProject([], 1)).toBeNull());
});

const tpl = (id: number, name: string, projectId: number | null, project = ""): Template => ({
  id,
  name,
  project_id: projectId,
  project_name: project,
  slug: "",
  type: "documentation",
  created_by: null,
  updated_by: null,
  created_at: 0,
  updated_at: 0,
  can_manage: false,
});

describe("templates", () => {
  const list = [
    tpl(1, "Runbook", 7, "Ops"),
    tpl(2, "Meeting", null),
    tpl(3, "ADR", 5, "Api"),
    tpl(4, "Postmortem", 7, "Ops"),
  ];
  it("offers All, Workspace and the projects by name", () =>
    expect(templateScopes(list)).toEqual([
      { value: "all", label: "All scopes" },
      { value: "workspace", label: "Workspace" },
      { value: "p5", label: "Api" },
      { value: "p7", label: "Ops" },
    ]));
  it("omits Workspace when there are no workspace templates", () =>
    expect(templateScopes([list[0] as Template]).map((s) => s.value)).toEqual(["all", "p7"]));
  it("parses project scopes", () => {
    expect(scopeProjectId("p7")).toBe(7);
    expect(scopeProjectId("all")).toBeNull();
    expect(scopeProjectId("workspace")).toBeNull();
    expect(scopeProjectId("px")).toBeNull();
  });
  const ids = (scope: string, q = "") => filterTemplatesByScope(list, scope, q).map((t) => t.id);
  it("filters by scope and sorts by name", () => {
    expect(ids("all")).toEqual([3, 2, 4, 1]);
    expect(ids("workspace")).toEqual([2]);
    expect(ids("p7")).toEqual([4, 1]);
    expect(ids("p7", "run")).toEqual([1]);
  });
});

describe("isStaleProject", () => {
  const projects = [{ id: 1 }, { id: 2 }];
  it("is stale when the requested project is not visible", () =>
    expect(isStaleProject(projects, 99)).toBe(true));
  it("is stale when there are no projects", () => expect(isStaleProject([], 1)).toBe(true));
  it("keeps a visible one", () => expect(isStaleProject(projects, 2)).toBe(false));
  it("ignores no request", () => expect(isStaleProject(projects, undefined)).toBe(false));
  it("waits for the projects", () => expect(isStaleProject(undefined, 99)).toBe(false));
});
