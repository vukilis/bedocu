import { describe, expect, it } from "vitest";
import { parseLinkTarget, previewExcerpt } from "./link-target";

describe("parseLinkTarget", () => {
  it.each([
    ["/d/42", { kind: "id", id: 42 }],
    ["/d/42?edit=true", { kind: "id", id: 42 }],
    ["/docs/proj/guide/plan", { kind: "path", splat: "proj/guide/plan" }],
    ["/docs/proj/plan.md#intro", { kind: "path", splat: "proj/plan.md" }],
    ["/docs/proj/plan/", { kind: "path", splat: "proj/plan" }],
    ["/docs/", null],
    ["/d/abc", null],
    ["https://example.com/docs/a/b", null],
    ["/settings", null],
  ])("%s", (href, want) => {
    expect(parseLinkTarget(href)).toEqual(want);
  });
});

describe("previewExcerpt", () => {
  it("returns the first lines as plain text", () => {
    const md = [
      "# Plan",
      "",
      "Some **bold** and [a link](../x.md) text.",
      "",
      "```bash",
      "rm -rf /",
      "```",
      "- [x] done item",
      "> quoted `code`",
      "more",
    ].join("\n");
    expect(previewExcerpt(md, "Plan")).toEqual([
      "Some bold and a link text.",
      "done item",
      "quoted code",
    ]);
  });
  it("keeps a first heading that is not the title", () => {
    expect(previewExcerpt("## Setup\ntext", "Plan")).toEqual(["Setup", "text"]);
  });
  it("skips rules, table separators and images", () => {
    const md = "---\n| a | b |\n|---|:--:|\n| 1 | 2 |\n![img](x.png)";
    expect(previewExcerpt(md, "")).toEqual(["a b", "1 2"]);
  });
  it("cuts long lines and an unclosed fence hides the rest", () => {
    expect(previewExcerpt(`${"x".repeat(20)}\n~~~\ncode`, "", 3, 10)).toEqual(["xxxxxxxxx…"]);
  });
  it("is empty for an empty note", () => {
    expect(previewExcerpt("", "T")).toEqual([]);
  });
});
