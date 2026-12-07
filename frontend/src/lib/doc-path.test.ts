import { describe, expect, it } from "vitest";
import { documentPath, documentSplat, parseDocumentPath } from "./doc-path";

describe("documentPath", () => {
  it.each([
    [{ category: "ideas", folder: "", slug: "todo" }, "/docs/ideas/todo"],
    [
      { category: "projekat", folder: "api/v2", slug: "plan-rada" },
      "/docs/projekat/api/v2/plan-rada",
    ],
  ])("%o → %s", (loc, want) => {
    expect(documentPath(loc)).toBe(want);
  });
});

describe("parseDocumentPath", () => {
  it.each([
    ["ideas/todo", { category: "ideas", folder: "", slug: "todo" }],
    ["projekat/api/v2/plan-rada", { category: "projekat", folder: "api/v2", slug: "plan-rada" }],
    ["projekat/api/v2/plan-rada.md", { category: "projekat", folder: "api/v2", slug: "plan-rada" }],
    ["projekat//api/plan/", { category: "projekat", folder: "api", slug: "plan" }],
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
    const loc = { category: "c-2", folder: "a/b/c", slug: "x" };
    expect(parseDocumentPath(documentPath(loc).slice("/docs/".length))).toEqual(loc);
    expect(parseDocumentPath(documentSplat(loc))).toEqual(loc);
  });
});
