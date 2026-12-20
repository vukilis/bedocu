import { describe, expect, it } from "vitest";
import { createMarkdown, renderMarkdown } from "@/features/editor/markdown";
import { findTags, splitSearchTags, tagNames, tagQueryAt } from "./parse";

describe("tagNames", () => {
  it.each([
    ["#linux", ["linux"]],
    ["Uses #Linux and #linux/Arch.", ["linux", "linux/arch"]],
    ["(#docker) #k8s, #a1", ["docker", "k8s", "a1"]],
    ["trailing #ops/ #dev- #x_", ["ops", "dev", "x"]],
    ["#beleške is no tag", []],
    ["#123 needs a letter", []],
    ["C# and a#b and x/#y and &#38; and ##z and \\#esc and -#dash and _#u", []],
    ["# Heading", []],
    ["#a#b", ["a"]],
    ["`#code` and #real", ["real"]],
    ["[#text](#anchor) and [x](notes.md#frag)", ["text"]],
    ["[ref]: https://x.org/#frag", []],
    ["```\n#fenced\n```\n#after", ["after"]],
    ["~~~sh\n# comment #nope\n~~~", []],
    ["#ćevap", []],
    ["žuto #tag", ["tag"]],
  ])("%j → %j", (src, want) => {
    expect(tagNames(src)).toEqual(want);
  });

  it("drops a tag longer than 50 characters instead of truncating it", () => {
    expect(tagNames(`#${"a".repeat(51)}`)).toEqual([]);
    expect(tagNames(`#${"a".repeat(50)}`)).toEqual(["a".repeat(50)]);
  });

  it("keeps at most 64 distinct tags", () => {
    const src = Array.from({ length: 80 }, (_, i) => `#t${i}`).join(" ");
    expect(tagNames(src)).toHaveLength(64);
    expect(tagNames("#a #A #a")).toEqual(["a"]);
  });
});

describe("findTags", () => {
  it("returns offsets of the trimmed tag", () => {
    expect(findTags("see #Ops/ now")).toEqual([{ start: 4, end: 8, tag: "ops" }]);
  });
});

describe("tagQueryAt", () => {
  it.each([
    ["write #li", { start: 6, query: "li" }],
    ["#", { start: 0, query: "" }],
    ["C#", null],
    ["# Heading", null],
    ["a #Linux/Ar", { start: 2, query: "linux/ar" }],
  ])("%j", (text, want) => {
    expect(tagQueryAt(text)).toEqual(want);
  });
});

describe("tag chips", () => {
  const md = createMarkdown();
  const app = { projectId: 1, dir: "", noteDir: "ideas" };

  it("renders #tag as a chip in the app", () => {
    expect(renderMarkdown(md, "Uses #Linux/Arch.", app)).toBe(
      '<p>Uses <button type="button" class="tag" data-tag="linux/arch" title="Show notes tagged #linux/arch">#Linux/Arch</button>.</p>\n',
    );
  });

  it("leaves code, link text and the public page alone", () => {
    expect(renderMarkdown(md, "`#a` [#b](x.md)", app)).not.toContain('class="tag"');
    expect(renderMarkdown(md, "#a", { projectId: null, dir: "" })).toBe("<p>#a</p>\n");
  });
});

describe("splitSearchTags", () => {
  it.each([
    ["docker #Linux setup", { q: "docker setup", tag: "linux" }],
    ["#a #b", { q: "", tag: "a" }],
    ["C# notes", { q: "C# notes", tag: "" }],
    ["#123", { q: "#123", tag: "" }],
    ["  plain  ", { q: "plain", tag: "" }],
  ])("%j", (q, want) => {
    expect(splitSearchTags(q)).toEqual(want);
  });
});
