import { describe, expect, it } from "vitest";
import {
  appendBlock,
  attachmentNames,
  isInlineUpload,
  rebaseAttachmentLinks,
  resolveAttachmentUrl,
} from "./links";

describe("resolveAttachmentUrl", () => {
  it.each([
    [
      "project API",
      "../_attachments/1-a.png",
      { projectId: 4, dir: "x" },
      "/api/v1/projects/4/attachments/1-a.png",
    ],
    [
      "public share base",
      "../../_attachments/1-a.png",
      { projectId: null, dir: "a/b", attachmentBase: "/api/v1/public/shares/T/attachments/" },
      "/api/v1/public/shares/T/attachments/1-a.png",
    ],
    ["no location", "_attachments/1-a.png", { projectId: null, dir: "" }, "_attachments/1-a.png"],
    ["outside _attachments", "../other.md", { projectId: 4, dir: "x" }, "../other.md"],
    [
      "absolute",
      "https://example.com/_attachments/a",
      { projectId: 4, dir: "" },
      "https://example.com/_attachments/a",
    ],
  ])("%s", (_name, href, env, want) => {
    expect(resolveAttachmentUrl(href, env)).toBe(want);
  });
});

// Same cases as TestRebaseAttachmentLinks in backend/internal/notes/links_test.go.
describe("rebaseAttachmentLinks", () => {
  it.each([
    [
      "root to nested",
      "![a](_attachments/1-a.png)",
      "",
      "api/v2",
      "![a](../../_attachments/1-a.png)",
    ],
    [
      "nested to root",
      "![a](../../_attachments/1-a.png)\n",
      "api/v2",
      "",
      "![a](_attachments/1-a.png)\n",
    ],
    [
      "angle brackets, title, fragment, ./",
      '![a](<./_attachments/1-a.png> "t") [b](_attachments/2-b.pdf#page=2)',
      "",
      "x",
      '![a](<../_attachments/1-a.png> "t") [b](../_attachments/2-b.pdf#page=2)',
    ],
    [
      "reference definition",
      '[img]: ../_attachments/1-a.png "t"',
      "x",
      "",
      '[img]: _attachments/1-a.png "t"',
    ],
    [
      "fenced code untouched",
      "```md\n![a](_attachments/1-a.png)\n```\n![b](_attachments/2-b.png)",
      "",
      "x",
      "```md\n![a](_attachments/1-a.png)\n```\n![b](../_attachments/2-b.png)",
    ],
    [
      "project root into a collection folder",
      "![a](_attachments/1-a.png)",
      "",
      "guide/api",
      "![a](../../_attachments/1-a.png)",
    ],
    [
      "between collections at the same depth",
      "![a](../../_attachments/1-a.png)",
      "guide/api",
      "ref/v2",
      "![a](../../_attachments/1-a.png)",
    ],
    [
      "outside links untouched",
      "[a](../_attachments/1.png) [b](/_attachments/2.png) [c](https://x/_attachments/3.png) [d](_attachments/s/4.png)",
      "",
      "x",
      "[a](../_attachments/1.png) [b](/_attachments/2.png) [c](https://x/_attachments/3.png) [d](_attachments/s/4.png)",
    ],
  ])("%s", (_, input, from, to, want) => {
    expect(rebaseAttachmentLinks(input, from, to)).toBe(want);
  });
});

describe("appendBlock", () => {
  it.each([
    ["", "[a](x)\n"],
    ["text", "\n\n[a](x)\n"],
    ["text\n", "\n[a](x)\n"],
    ["text\n\n", "[a](x)\n"],
  ])("appends after %j", (text, want) => {
    expect(appendBlock(text, "[a](x)")).toBe(want);
  });
});

describe("isInlineUpload", () => {
  it("inlines images only", () => {
    expect(isInlineUpload("image/png")).toBe(true);
    expect(isInlineUpload("application/pdf")).toBe(false);
    expect(isInlineUpload("")).toBe(false);
  });
});

describe("attachmentNames", () => {
  it.each([
    ["no links", "_templates", []],
    [
      "![a](../_attachments/a.png) [b](../_attachments/b.pdf#p) ![a](../_attachments/a.png)",
      "_templates",
      ["a.png", "b.pdf"],
    ],
    ["```\n![a](../_attachments/a.png)\n```\n", "_templates", []],
    ["[x](_attachments/a.png)", "", ["a.png"]],
    ["[x](../_attachments/a.png)", "", []],
    ["[x](https://e.com/_attachments/a.png)", "_templates", []],
  ])("%j from %j", (content, dir, want) => {
    expect(attachmentNames(content, dir)).toEqual(want);
  });
});
