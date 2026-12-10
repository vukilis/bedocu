import { describe, expect, it } from "vitest";
import { canDrop, type DropTarget } from "./document-dnd";

const doc = { project_id: 1, folder: "api/v2" };
const target = (t: Partial<DropTarget>): DropTarget => ({
  projectId: 1,
  folder: "",
  label: "Docs",
  writable: true,
  ...t,
});

describe("canDrop", () => {
  it.each([
    ["own folder", target({ folder: "api/v2" }), false],
    ["project root", target({}), true],
    ["parent folder", target({ folder: "api" }), true],
    ["other project, same folder path", target({ projectId: 2, folder: "api/v2" }), true],
    ["read-only project", target({ projectId: 2, writable: false }), false],
  ])("%s", (_name, t, want) => {
    expect(canDrop(doc, t)).toBe(want);
  });
});
