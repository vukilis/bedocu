import { describe, expect, it } from "vitest";
import { createMarkdown, renderMarkdown } from "@/features/editor/markdown";
import { embedHeight, parseEmbedFence } from "./markdown";

const VIDEO = "https://youtu.be/M7lc1UVf-VE";
const SHEET =
  "https://docs.google.com/spreadsheets/d/1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms/edit";

const md = createMarkdown(undefined, { sourceLines: true });
const render = (src: string, embeds: readonly string[] | undefined = ["youtube"]) =>
  renderMarkdown(md, src, { projectId: 7, dir: "", embeds });

describe("parseEmbedFence", () => {
  it.each([
    ["embed", VIDEO, { url: VIDEO, title: "", height: 0 }],
    ["embed", `\n  <${VIDEO}>  \n`, { url: VIDEO, title: "", height: 0 }],
    [
      'embed height=600 title="Team roadmap"',
      VIDEO,
      { url: VIDEO, title: "Team roadmap", height: 600 },
    ],
    ["embed title=Demo HEIGHT=300px", VIDEO, { url: VIDEO, title: "Demo", height: 300 }],
    [
      "embed height=600",
      `${VIDEO}\nheight = 700\ntitle: x\ntitle=  Our   team's "plan" \n`,
      { url: VIDEO, title: `Our team's "plan"`, height: 700 },
    ],
    // Unknown options do nothing.
    [
      'embed src="https://evil.example" allow=camera onload=alert(1) sandbox=""',
      VIDEO,
      { url: VIDEO, title: "", height: 0 },
    ],
    ["embed", "", { url: "", title: "", height: 0 }],
  ])("%s", (info, content, want) => {
    expect(parseEmbedFence(info, content)).toEqual(want);
  });

  it("bounds the title", () => {
    expect(parseEmbedFence(`embed title="${"x".repeat(500)}"`, VIDEO).title).toHaveLength(120);
  });

  it.each([
    ["600", 600],
    ["600PX", 600],
    ["1", 160],
    ["99999", 1600],
    ["0", 0],
    ["-5", 0],
    ["50%", 0],
    ["600;position:fixed", 0],
    ["1e9", 0],
    ["", 0],
    [undefined, 0],
  ])("height %s → %d", (v, want) => {
    expect(embedHeight(v)).toBe(want);
  });
});

describe("rendered embeds", () => {
  const isCard = (html: string) => html.includes('<figure class="embed"');

  it("turns a provider's address alone in a paragraph into a card", () => {
    expect(render(`Intro\n\n${VIDEO}\n\nOutro`)).toBe(
      '<p data-line="0">Intro</p>\n' +
        `<figure class="embed" tabindex="-1" data-line="2" data-embed="${VIDEO}">` +
        '<figcaption class="embed-head"><span class="embed-text">' +
        `<span class="embed-label">YouTube</span><span class="embed-title">${VIDEO}</span></span>` +
        `<span class="embed-actions"><button type="button" class="embed-load" aria-label="Load YouTube: ${VIDEO}">Load</button>` +
        `<a class="embed-open" href="${VIDEO}" target="_blank" rel="noopener noreferrer">Open in new tab</a></span>` +
        "</figcaption></figure>\n" +
        '<p data-line="4">Outro</p>\n',
    );
  });

  it.each([
    ["an autolink", `<${VIDEO}>`],
    ["spaces around", `  ${VIDEO}  `],
    ["a quote", `> ${VIDEO}`],
    ["a loose list item", `- one\n\n  ${VIDEO}`],
    ["a fence", `\`\`\`embed\n${VIDEO}\n\`\`\``],
    ["a fence of tildes", `~~~ embed height=300\n${VIDEO}\n~~~`],
  ])("also from %s", (_, src) => {
    expect(isCard(render(src))).toBe(true);
  });

  it.each([
    ["text before it", `See ${VIDEO}`],
    ["text on the next line", `${VIDEO}\nis the demo`],
    ["two addresses", `${VIDEO}\n${VIDEO}`],
    ["a link with a text", `[demo](${VIDEO})`],
    ["an autolink-like titled link", `[${VIDEO}](${VIDEO})`],
    ["a tight list item", `- ${VIDEO}`],
    ["a heading", `# ${VIDEO}`],
    ["inline code", `\`${VIDEO}\``],
    ["a code block", `\`\`\`\n${VIDEO}\n\`\`\``],
    ["another language", `\`\`\`embedded\n${VIDEO}\n\`\`\``],
    ["http", "http://youtu.be/M7lc1UVf-VE"],
    ["another site", "https://example.com/watch?v=M7lc1UVf-VE"],
    ["a host in the path", "https://evil.example/https://youtu.be/M7lc1UVf-VE"],
  ])("not with %s", (_, src) => {
    expect(isCard(render(src))).toBe(false);
  });

  it("keeps the link of a provider that is off", () => {
    expect(render(SHEET)).toBe(renderMarkdown(md, SHEET, { projectId: 7, dir: "" }));
    const html = render(`\`\`\`embed title="Budget"\n${SHEET}\n\`\`\``);
    expect(html).toContain(
      `<a href="${SHEET}" target="_blank" rel="noopener noreferrer">Budget</a>`,
    );
    expect(html).not.toContain("embed-hint");
    expect(isCard(render(SHEET, ["googlesheets"]))).toBe(true);
    expect(isCard(render(VIDEO, []))).toBe(false);
  });

  it("explains a fence that can't be embedded", () => {
    const html = render("```embed\nhttps://example.com/a?b=1&c=2\n```");
    expect(html).toContain('<a href="https://example.com/a?b=1&amp;c=2" target="_blank"');
    expect(html).toContain("This address can't be embedded.");
    const none = render("```embed\n<iframe src=x>\n```");
    expect(none).toContain("&lt;iframe src=x&gt;");
    expect(none).toContain("embed-hint");
    expect(none).not.toContain("<a ");
  });

  it("is a plain link in exports, without hints", () => {
    for (const src of [VIDEO, `\`\`\`embed height=300\n${VIDEO}\n\`\`\``]) {
      expect(renderMarkdown(md, src, { projectId: 7, dir: "" })).toBe(
        `<p data-line="0"><a href="${VIDEO}" target="_blank" rel="noopener noreferrer">${VIDEO}</a></p>\n`,
      );
    }
    expect(
      renderMarkdown(md, "```embed\nhttps://example.com/\n```", { projectId: 7, dir: "" }),
    ).not.toContain("embed-hint");
  });

  it("carries the options", () => {
    const html = render(`\`\`\`embed height=9999 title="A <b> & "B""\n${VIDEO}\n\`\`\``);
    expect(html).toContain('data-height="1600"');
    expect(html).toContain('<span class="embed-title">A &lt;b&gt; &amp;</span>');
  });

  // Whatever a note says, the tags and attributes of an embed are ours and
  // none of them is a frame.
  it.each([
    `\`\`\`embed title="x\\" onload=\\"alert(1)"\n${VIDEO}\n\`\`\``,
    `\`\`\`embed title='"><iframe src=//evil.example>'\n${VIDEO}\n\`\`\``,
    `\`\`\`embed\n${VIDEO}\ntitle="><script>alert(1)</script>\nheight=1" onload="x\n\`\`\``,
    `\`\`\`embed\n${VIDEO}" onload="alert(1)\n\`\`\``,
    "```embed\njavascript:alert(1)\n```",
    "```embed\ndata:text/html,<script>alert(1)</script>\n```",
    "```embed\n//evil.example/x\n```",
    '```embed\nhttps://evil.example/"onmouseover="alert(1)\n```',
    '<iframe src="https://www.youtube-nocookie.com/embed/M7lc1UVf-VE"></iframe>',
    `<figure class="embed" data-embed="https://evil.example"></figure>\n\n${VIDEO}`,
    `${VIDEO}?x="onload="alert(1)`,
  ])("stays inert: %s", (src) => {
    const html = render(src, ["youtube"]);
    expect(html).not.toMatch(/<(?:iframe|script|object|embed)\b/i);
    for (const [, tag, attrs] of html.matchAll(/<([a-z]+)((?:\s+[a-z-]+="[^"]*")*)>/g)) {
      const names = [...(attrs ?? "").matchAll(/([a-z-]+)="/g)].map((m) => m[1] ?? "");
      expect([
        tag,
        names.filter(
          (n) =>
            !/^(?:class|tabindex|data-(?:line|embed|height)|type|aria-label|href|target|rel)$/.test(
              n,
            ),
        ),
      ]).toEqual([tag, []]);
    }
    // Nothing that looks like a tag is left over from the pattern above.
    expect(html.replace(/<\/?[a-z]+(?:\s+[a-z-]+="[^"]*")*>/g, "")).not.toMatch(/[<>]/);
    for (const [, href = ""] of html.matchAll(/href="([^"]*)"/g)) {
      expect(href).toMatch(/^https:\/\//);
    }
  });
});
