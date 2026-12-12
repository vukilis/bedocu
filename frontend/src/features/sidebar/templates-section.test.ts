import { describe, expect, it } from "vitest";
import type { Template } from "@/lib/api/types";
import { groupTemplates } from "./TemplatesSection";

const tpl = (id: number, project_id: number | null, project_name = ""): Template => ({
  id,
  project_id,
  project_name,
  name: `T${id}`,
  slug: `t${id}`,
  type: "documentation",
  created_by: null,
  updated_by: null,
  created_at: 0,
  updated_at: 0,
  can_manage: false,
});

describe("groupTemplates", () => {
  it("puts workspace templates first and groups the rest by project in order", () => {
    const groups = groupTemplates([
      tpl(1, 5, "Beta"),
      tpl(2, null),
      tpl(3, 4, "Alpha"),
      tpl(4, 5, "Beta"),
    ]);
    expect(groups.map((g) => [g.label, g.items.map((t) => t.id)])).toEqual([
      ["Workspace", [2]],
      ["Beta", [1, 4]],
      ["Alpha", [3]],
    ]);
  });

  it("is empty for no templates", () => {
    expect(groupTemplates([])).toEqual([]);
  });
});
