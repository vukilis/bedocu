import { describe, expect, it } from "vitest";
import {
  mapLinkTargets,
  noteDir,
  noteHref,
  noteLinkTarget,
  rebaseNoteLinks,
  relativeNoteLink,
} from "./links";
import { createMarkdown, renderMarkdown } from "./markdown";
import { findMentions, mentionQueryAt, mentionSuggestions } from "./mentions";

describe("note links", () => {
  it.each([
    ["ideas", "plan.md", "ideas/plan.md", ""],
    ["ideas/api", "../plan.md#goals", "ideas/plan.md", "#goals"],
    ["ideas/api", "../../other/x/y.md", "other/x/y.md", ""],
    ["ideas", "./api/z.md?x=1", "ideas/api/z.md", "?x=1"],
  ])("resolves %s → %s", (dir, target, path, suffix) => {
    expect(noteLinkTarget(dir, target)).toEqual({ path, suffix });
  });

  it.each([
    ["ideas", "../../x/plan.md"], // leaves the notes root
    ["ideas", "../plan.md"], // no project
    ["ideas", "/ideas/plan.md"],
    ["ideas", "https://x.org/a.md"],
    ["ideas", "_attachments/a.md"],
    ["ideas", "Plan.md"],
    ["ideas", "plan.txt"],
  ])("rejects %s %s", (dir, target) => {
    expect(noteLinkTarget(dir, target)).toBeNull();
  });

  it.each([
    ["ideas", "ideas/plan.md", "plan.md"],
    ["ideas/api", "ideas/plan.md", "../plan.md"],
    ["ideas", "ideas/api/v2/plan.md", "api/v2/plan.md"],
    ["ideas/api", "other/x/plan.md", "../../other/x/plan.md"],
  ])("relative link from %s to %s", (dir, path, want) => {
    expect(relativeNoteLink(dir, path)).toBe(want);
    expect(noteLinkTarget(dir, want)?.path).toBe(path);
  });

  it("accepts a collection plus the deepest folder, not deeper", () => {
    const deepest = "p/guide/a/b/c/d/e/f/g/h"; // project, collection, 8 folders
    expect(noteLinkTarget(deepest, "plan.md")?.path).toBe(`${deepest}/plan.md`);
    expect(noteLinkTarget(deepest, "i/plan.md")).toBeNull();
  });

  it("resolves links between notes in collections", () => {
    const from = noteDir("ideas", "guide/api");
    expect(from).toBe("ideas/guide/api");
    expect(noteDir("ideas", "")).toBe("ideas");
    expect(relativeNoteLink(from, "ideas/ref/plan.md")).toBe("../../ref/plan.md");
    expect(noteHref(from, "../../ref/plan.md")).toBe("/docs/ideas/ref/plan");
  });

  it("maps to in-app URLs", () => {
    expect(noteHref("ideas/api", "../plan.md#x")).toBe("/docs/ideas/plan#x");
    expect(noteHref("ideas", "nope.txt")).toBeNull();
  });

  it("rebases outside code fences", () => {
    const src = "[a](plan.md)\n```\n[b](plan.md)\n```\n[c]: <plan.md#x>\n";
    expect(rebaseNoteLinks(src, "ideas", "other/deep")).toBe(
      "[a](../../ideas/plan.md)\n```\n[b](plan.md)\n```\n[c]: <../../ideas/plan.md#x>\n",
    );
    expect(rebaseNoteLinks(src, "ideas", "ideas")).toBe(src);
  });

  it("mapLinkTargets leaves untouched content as is", () => {
    expect(mapLinkTargets("[a](b) ![c](d)", () => null)).toBe("[a](b) ![c](d)");
  });
});

describe("mentions", () => {
  const known = new Set(["alice", "bob", "đorđe"]);

  it("finds known users only", () => {
    const text = "Hi @Alice, @bob. mail a@bob.com x/@bob @carol (@đorđe)";
    expect(findMentions(text, known).map((m) => text.slice(m.start, m.end))).toEqual([
      "@Alice",
      "@bob",
      "@đorđe",
    ]);
  });

  it.each([
    ["hello @al", { start: 6, query: "al" }],
    ["@", { start: 0, query: "" }],
    ["(@Plan", { start: 1, query: "Plan" }],
    ["@Plan ro", null],
    ["mail a@b", null],
    ["no at", null],
  ])("query at %j", (text, want) => {
    expect(mentionQueryAt(text)).toEqual(want);
  });

  it("suggests users, then notes as relative links", () => {
    const items = mentionSuggestions(
      [{ username: "bob", display_name: "Bob B" }],
      [{ title: "Plan [v2]", path: "ideas/api/plan.md", where: "Ideas / api" }],
      "ideas",
    );
    expect(items.map((i) => i.insertText)).toEqual(["@bob ", "[Plan \\[v2\\]](api/plan.md)"]);
    expect(items[1]?.filterText.startsWith("@")).toBe(true);
  });
});

describe("rendering", () => {
  const md = createMarkdown();

  it("turns note links into in-app links and known @names into chips", () => {
    const html = renderMarkdown(md, "See [plan](../plan.md) @bob @Alice and `@bob` [@bob](x)", {
      projectId: 1,
      dir: "api",
      noteDir: "ideas/api",
      mentions: new Set(["bob", "alice"]),
      me: "alice",
    });
    expect(html).toContain('<a href="/docs/ideas/plan" class="note-link">plan</a>');
    expect(html).toContain('<span class="mention">@bob</span>');
    expect(html).toContain('<span class="mention mention-me">@Alice</span>');
    expect(html).toContain("<code>@bob</code>");
    expect(html).toContain('<a href="x">@bob</a>');
  });

  it("leaves note links inert on the public page", () => {
    const html = renderMarkdown(md, "[plan](plan.md) [att](_attachments/a.md)", {
      projectId: null,
      dir: "",
      attachmentBase: "/api/v1/public/shares/T/attachments/",
    });
    expect(html).toContain("<a>plan</a>");
    expect(html).toContain('href="/api/v1/public/shares/T/attachments/a.md"');
  });
});
