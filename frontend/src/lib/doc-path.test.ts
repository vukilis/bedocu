import { describe, expect, it } from "vitest";
import {
  documentPath,
  documentSplat,
  findDocumentAt,
  locationDir,
  parseDocumentPath,
} from "./doc-path";

describe("documentPath", () => {
  it.each([
    [{ project: "ideas", dir: "", slug: "todo" }, "/docs/ideas/todo"],
    [{ project: "projekat", dir: "api/v2", slug: "plan-rada" }, "/docs/projekat/api/v2/plan-rada"],
  ])("%o → %s", (loc, want) => {
    expect(documentPath(loc)).toBe(want);
  });
});

describe("parseDocumentPath", () => {
  it.each([
    ["ideas/todo", { project: "ideas", dir: "", slug: "todo" }],
    ["projekat/api/v2/plan-rada", { project: "projekat", dir: "api/v2", slug: "plan-rada" }],
    ["projekat/api/v2/plan-rada.md", { project: "projekat", dir: "api/v2", slug: "plan-rada" }],
    ["projekat//api/plan/", { project: "projekat", dir: "api", slug: "plan" }],
  ])("%s", (splat, want) => {
    expect(parseDocumentPath(splat)).toEqual(want);
  });

  it.each(["", "ideas", "ideas/Todo", "ideas/../etc", "ideas/a b", "ideas/%E0%A4%A"])(
    "rejects %j",
    (splat) => {
      expect(parseDocumentPath(splat)).toBeNull();
    },
  );

  it("round-trips", () => {
    const loc = { project: "c-2", dir: "a/b/c", slug: "x" };
    expect(parseDocumentPath(documentPath(loc).slice("/docs/".length))).toEqual(loc);
    expect(parseDocumentPath(documentSplat(loc))).toEqual(loc);
  });
});

describe("locationDir", () => {
  it.each([
    [null, "", ""],
    [undefined, "", ""],
    // A folder needs a collection; without one the note is at the project root.
    [null, "api", ""],
    ["guide", "", "guide"],
    ["guide", "api/v2", "guide/api/v2"],
  ])("%j + %j → %j", (collection, folder, want) => {
    expect(locationDir(collection, folder)).toBe(want);
  });

  it("builds the path of a note in a collection folder", () => {
    const dir = locationDir("guide", "api/v2");
    expect(documentPath({ project: "projekat", dir, slug: "plan" })).toBe(
      "/docs/projekat/guide/api/v2/plan",
    );
  });
});

describe("findDocumentAt", () => {
  // dir = [<collection-slug>/][<folder>]; folder alone is relative to the collection.
  const docs = [
    { id: 1, dir: "", folder: "", slug: "plan" },
    { id: 2, dir: "guide", folder: "", slug: "plan" },
    { id: 3, dir: "guide/api", folder: "api", slug: "plan" },
    { id: 4, dir: "ref/api", folder: "api", slug: "plan" },
  ];
  it.each([
    ["p/plan", 1],
    ["p/guide/plan", 2],
    ["p/guide/api/plan", 3],
    ["p/ref/api/plan.md", 4],
    ["p/api/plan", undefined], // a folder outside a collection is not a location
    ["p/guide/missing", undefined],
  ])("%s → %s", (splat, want) => {
    const loc = parseDocumentPath(splat);
    expect(loc).not.toBeNull();
    if (loc) expect(findDocumentAt(docs, loc)?.id).toBe(want);
  });

  it("handles an unloaded list", () => {
    expect(findDocumentAt(undefined, { dir: "", slug: "x" })).toBeUndefined();
  });
});
