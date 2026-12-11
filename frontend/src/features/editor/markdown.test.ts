import { describe, expect, it } from "vitest";
import { dirDepth, relativeFromDir, resolveAttachmentUrl } from "./links";
import { createMarkdown, renderMarkdown } from "./markdown";

const env = (dir: string) => ({ projectId: 7, dir });

describe("relative attachment links", () => {
  it.each([
    ["", 0, "_attachments/a.png"],
    ["api", 1, "../_attachments/a.png"],
    ["api/v2", 2, "../../_attachments/a.png"],
    [" api / v2 /", 2, "../../_attachments/a.png"],
    // A collection counts as a level: dir = <collection>/<folder>.
    ["guide/api/v2", 3, "../../../_attachments/a.png"],
  ])("dir %j", (dir, depth, link) => {
    expect(dirDepth(dir)).toBe(depth);
    expect(relativeFromDir(dir, "_attachments/a.png")).toBe(link);
  });

  it.each([
    ["_attachments/a.png", "", "/api/v1/projects/7/attachments/a.png"],
    ["./_attachments/a.png", "", "/api/v1/projects/7/attachments/a.png"],
    ["../../_attachments/a.png", "api/v2", "/api/v1/projects/7/attachments/a.png"],
    // Wrong depth: resolves to api/_attachments, which is not the project's.
    ["../_attachments/a.png", "api/v2", "../_attachments/a.png"],
    ["https://example.com/a.png", "", "https://example.com/a.png"],
    ["/abs/a.png", "", "/abs/a.png"],
    ["#anchor", "", "#anchor"],
    ["other-doc.md", "", "other-doc.md"],
    ["_attachments/sub/a.png", "", "_attachments/sub/a.png"],
    ["../../../_attachments/a.png", "guide/api/v2", "/api/v1/projects/7/attachments/a.png"],
  ])("resolves %s from %j", (href, dir, want) => {
    expect(resolveAttachmentUrl(href, env(dir))).toBe(want);
  });

  it("leaves links alone without a project", () => {
    expect(resolveAttachmentUrl("_attachments/a.png", { projectId: null, dir: "" })).toBe(
      "_attachments/a.png",
    );
  });
});

describe("createMarkdown", () => {
  const md = createMarkdown();

  it("escapes raw HTML", () => {
    const html = renderMarkdown(
      md,
      '<script>alert(1)</script>\n\n<img src=x onerror="alert(1)">',
      env(""),
    );
    expect(html).not.toContain("<script");
    expect(html).not.toContain("<img");
    expect(html).toContain("&lt;script&gt;");
  });

  it("marks blocks with their source line only when asked", () => {
    const src = "# Title\n\nText\n\n- one\n- two\n";
    const lined = renderMarkdown(createMarkdown(undefined, { sourceLines: true }), src, env(""));
    expect(lined).toContain('<h1 data-line="0">');
    expect(lined).toContain('<p data-line="2">');
    expect(lined).toContain('<li data-line="5">');
    expect(renderMarkdown(md, src, env(""))).not.toContain("data-line");
  });

  it("drops javascript: links", () => {
    expect(renderMarkdown(md, "[x](javascript:alert(1))", env(""))).not.toContain(
      'href="javascript',
    );
  });

  it("renders task lists", () => {
    const html = renderMarkdown(md, "- [ ] todo\n- [x] done\n- plain", env(""));
    expect(html).toContain('<li class="task-list-item"><input type="checkbox"');
    expect(html).toMatch(/disabled checked> done/);
    expect(html).toMatch(/disabled> todo/);
    expect(html).toContain("<li>plain</li>");
  });

  it("rewrites attachment images and opens external links in a new tab", () => {
    const html = renderMarkdown(
      md,
      "![shot](../_attachments/s.png) [site](https://example.com)",
      env("api"),
    );
    expect(html).toContain('src="/api/v1/projects/7/attachments/s.png"');
    expect(html).toContain('target="_blank" rel="noopener noreferrer"');
  });

  it("uses the highlighter for fences", () => {
    const hl = createMarkdown((code, info) =>
      info === "go" ? `<pre class="hl">${code}</pre>` : null,
    );
    expect(renderMarkdown(hl, "```go\nx\n```", env(""))).toContain('<pre class="hl">x\n</pre>');
    expect(renderMarkdown(hl, "```text\n<b>\n```", env(""))).toContain("&lt;b&gt;");
  });
});
