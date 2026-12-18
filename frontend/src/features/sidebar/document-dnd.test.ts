import { describe, expect, it } from "vitest";
import type { Collection, DocumentSummary } from "@/lib/api/types";
import {
  canDrop,
  canDropCollection,
  canDropFolder,
  canDropItem,
  type Dragged,
  type DropTarget,
  handlesDrag,
} from "./document-dnd";

const doc = { project_id: 1, collection_id: 5, folder: "api/v2" };
const target = (t: Partial<DropTarget>): DropTarget => ({
  projectId: 1,
  collectionId: null,
  folder: "",
  label: "Docs",
  writable: true,
  ...t,
});

describe("canDrop", () => {
  it.each([
    ["own folder", target({ collectionId: 5, folder: "api/v2" }), false],
    ["project root", target({}), true],
    ["collection root", target({ collectionId: 5 }), true],
    ["parent folder", target({ collectionId: 5, folder: "api" }), true],
    ["other collection, same folder path", target({ collectionId: 6, folder: "api/v2" }), true],
    [
      "other project, same folder path",
      target({ projectId: 2, collectionId: 5, folder: "api/v2" }),
      true,
    ],
    ["read-only project", target({ projectId: 2, writable: false }), false],
  ])("%s", (_name, t, want) => {
    expect(canDrop(doc, t)).toBe(want);
  });
});

describe("canDropCollection", () => {
  const c = { project_id: 1 };
  it.each([
    ["own project", target({}), false],
    ["other project", target({ projectId: 2 }), true],
    ["read-only project", target({ projectId: 2, writable: false }), false],
    ["a collection in another project", target({ projectId: 2, collectionId: 7 }), false],
    ["a folder in another project", target({ projectId: 2, collectionId: 7, folder: "a" }), false],
  ])("%s", (_name, t, want) => {
    expect(canDropCollection(c, t)).toBe(want);
  });
});

describe("canDropFolder", () => {
  const f = { collectionId: 5, folder: "api/v2" };
  it.each([
    ["itself", target({ collectionId: 5, folder: "api/v2" }), false],
    ["its sub-folder", target({ collectionId: 5, folder: "api/v2/x" }), false],
    ["its own parent", target({ collectionId: 5, folder: "api" }), false],
    ["collection root", target({ collectionId: 5 }), true],
    ["a sibling", target({ collectionId: 5, folder: "web" }), true],
    ["another collection", target({ collectionId: 6, folder: "api" }), true],
    ["another project", target({ projectId: 2, collectionId: 9 }), true],
    ["a project root", target({ projectId: 2 }), false],
    ["read-only project", target({ projectId: 2, collectionId: 9, writable: false }), false],
  ])("%s", (_name, t, want) => {
    expect(canDropFolder(f, t)).toBe(want);
  });
});

describe("handlesDrag / canDropItem", () => {
  const note: Dragged = {
    kind: "document",
    doc: {
      ...doc,
      id: 1,
      type: "documentation",
      dir: "x/api/v2",
      title: "",
      slug: "a",
      version: 1,
      updated_at: 0,
      updated_by: null,
      can_write: true,
    } satisfies DocumentSummary,
  };
  const collection: Dragged = {
    kind: "collection",
    collection: {
      id: 5,
      project_id: 1,
      name: "Guide",
      slug: "guide",
      icon: "",
      color: "",
      can_read: true,
      can_write: true,
      can_manage: false,
      position: 0,
      created_at: 0,
      updated_at: 0,
    } satisfies Collection,
  };
  it("lets collection and folder targets pass a dragged collection on to their project", () => {
    expect(handlesDrag(collection, target({ projectId: 2, collectionId: 7 }))).toBe(false);
    expect(handlesDrag(collection, target({ projectId: 2 }))).toBe(true);
    expect(handlesDrag(note, target({ collectionId: 7, folder: "a" }))).toBe(true);
  });
  const folder: Dragged = {
    kind: "folder",
    folder: { projectId: 1, collectionId: 5, folder: "a" },
  };
  it("lets a project root pass a dragged folder by (folders live in collections)", () => {
    expect(handlesDrag(folder, target({}))).toBe(false);
    expect(handlesDrag(folder, target({ collectionId: 7 }))).toBe(true);
    expect(canDropItem(folder, target({ collectionId: 5, folder: "b" }))).toBe(true);
    expect(canDropItem(folder, target({ collectionId: 5 }))).toBe(false);
  });
  it("applies the rule of the dragged kind", () => {
    expect(canDropItem(note, target({}))).toBe(true);
    expect(canDropItem(note, target({ collectionId: 5, folder: "api/v2" }))).toBe(false);
    expect(canDropItem(collection, target({}))).toBe(false);
    expect(canDropItem(collection, target({ projectId: 2 }))).toBe(true);
  });
});
