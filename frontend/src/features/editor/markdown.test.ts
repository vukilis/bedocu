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

  it("marks each task checkbox with its source line", () => {
    const src = "# T\n\n- [ ] a\n  - [x] nested\n\n```\n- [ ] code\n```\n\n1. [X] b\n";
    const html = renderMarkdown(md, src, env(""));
    const lines = [...html.matchAll(/data-task-line="(\d+)"/g)].map((m) => Number(m[1]));
    expect(lines).toEqual([2, 3, 9]);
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

describe("code figures", () => {
  const md = createMarkdown();
  const install = { projectId: 7, dir: "", docType: "install" as const };
  const src = [
    "```bash os=linux",
    "apt install x",
    "```",
    "",
    "```console nostep",
    "$ x --version",
    "```",
    "",
    "```pwsh os=windows",
    "winget install x",
    "```",
    "",
    "```json",
    "{}",
    "```",
  ].join("\n");

  it("numbers the shell steps of install notes", () => {
    const html = renderMarkdown(md, src, install);
    expect(html.match(/<figure class="code-figure code-step"/g)).toHaveLength(3);
    expect(html).toContain(
      '<span class="code-step-num">Step 1</span><span class="code-figure-label">Linux · bash</span>',
    );
    // nostep: unnumbered, still a figure with a Copy button.
    expect(html).toContain(
      '<figcaption class="code-figure-head"><span class="code-figure-label">console</span><button type="button" class="code-copy">Copy</button>',
    );
    expect(html).toContain(
      '<span class="code-step-num">Step 2</span><span class="code-figure-label">Windows · pwsh</span>',
    );
    expect(html).not.toContain("Step 3");
    expect(html).toContain('data-lang="console"');
    // Not a shell: a plain block.
    expect(html).toContain('<pre><code class="language-json">{}\n</code></pre>');
  });

  it("numbers again from 1 on every render", () => {
    renderMarkdown(md, src, install);
    expect(renderMarkdown(md, src, install)).toContain("Step 1<");
  });

  it("passes only the language to the highlighter and moves data-line to the figure", () => {
    const langs: string[] = [];
    const hl = createMarkdown(
      (code, info) => {
        langs.push(info);
        return `<pre class="shiki">${code}</pre>`;
      },
      { sourceLines: true },
    );
    const html = renderMarkdown(hl, "# T\n\n```bash os=linux nostep\nls\n```", install);
    expect(langs).toEqual(["bash"]);
    expect(html).toContain('<figure class="code-figure code-step" data-line="2" data-lang="bash">');
    expect(html).toContain('<pre class="shiki">ls\n</pre>\n</figure>');
  });

  it("escapes info string values", () => {
    const html = renderMarkdown(md, '```bash os=<b>"x\nls\n```', install);
    expect(html).toContain("&lt;b&gt;&quot;x · bash");
    expect(html).not.toContain("<b>");
  });

  it("labels diagram sources in diagram notes", () => {
    const html = renderMarkdown(
      md,
      "```mermaid\nflowchart LR\n  A --> B\n```\n\n```bash\nls\n```",
      {
        projectId: 7,
        dir: "",
        docType: "diagram",
      },
    );
    expect(html).toContain('<figure class="code-figure code-diagram" data-lang="mermaid">');
    expect(html).toContain("Diagram · mermaid");
    expect(html).toContain('<button type="button" class="diagram-source" aria-pressed="false">');
    expect(html).toContain("A --&gt; B");
    expect(html).toContain('<pre><code class="language-bash">ls\n</code></pre>');
  });

  it("leaves documentation notes alone", () => {
    for (const docType of [undefined, "documentation" as const]) {
      const html = renderMarkdown(md, src, { projectId: 7, dir: "", docType });
      expect(html).not.toContain("<figure");
    }
  });

  it("makes mermaid fences diagram figures in every note type", () => {
    for (const docType of [undefined, "documentation" as const, "install" as const]) {
      const html = renderMarkdown(md, "```mermaid\nA\n```", { projectId: 7, dir: "", docType });
      expect(html).toContain('<figure class="code-figure code-diagram" data-lang="mermaid">');
      expect(html).toContain("Diagram · mermaid");
    }
  });

  it("keeps other diagram languages as labelled source in diagram notes", () => {
    const html = renderMarkdown(md, "```plantuml\nA\n```", {
      projectId: 7,
      dir: "",
      docType: "diagram",
    });
    expect(html).toContain('data-lang="plantuml"');
    expect(html).toContain("Preview rendering comes in a later version");
    expect(html).not.toContain("diagram-source");
  });
});
