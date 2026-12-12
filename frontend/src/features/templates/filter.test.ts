import { describe, expect, it } from "vitest";
import type { Template } from "@/lib/api/types";
import { filterTemplates } from "./filter";

const tpl = (id: number, name: string, project: string | null): Template => ({
  id,
  name,
  project_id: project === null ? null : id,
  project_name: project ?? "",
  slug: "",
  type: "documentation",
  created_by: null,
  updated_by: null,
  created_at: 0,
  updated_at: 0,
  can_manage: false,
});

describe("filterTemplates", () => {
  const list = [
    tpl(1, "Meeting notes", null),
    tpl(2, "Runbook", "Platform"),
    tpl(3, "Đak izveštaj", "Ops"),
  ];
  const ids = (q: string) => filterTemplates(list, q).map((t) => t.id);

  it("keeps everything for an empty query", () => expect(ids("  ")).toEqual([1, 2, 3]));
  it("matches the name, case-insensitively", () => expect(ids("RUN")).toEqual([2]));
  it("matches the project name and the workspace", () => {
    expect(ids("platform")).toEqual([2]);
    expect(ids("workspace")).toEqual([1]);
  });
  it("needs every word", () => expect(ids("run ops")).toEqual([]));
  it("folds accents and đ", () => expect(ids("dak izvestaj")).toEqual([3]));
});
