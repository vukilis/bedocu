import { describe, expect, it } from "vitest";
import { type Block, frameAllowed, frameAttributes, matchBlocks } from "./host";
import { matchEmbed, PROVIDERS } from "./providers";

describe("frameAttributes", () => {
  it("are a fixed set around the built address", () => {
    const m = matchEmbed("https://youtu.be/M7lc1UVf-VE?autoplay=1&t=5");
    expect(m && frameAttributes(m, 'YouTube: A "demo"')).toEqual({
      src: "https://www.youtube-nocookie.com/embed/M7lc1UVf-VE?start=5",
      title: 'YouTube: A "demo"',
      sandbox: "allow-scripts allow-same-origin allow-popups",
      allow: "fullscreen",
      referrerpolicy: "strict-origin",
      loading: "lazy",
    });
  });

  it("tell only the players that need it where they run, and no more than the origin", () => {
    const policies = PROVIDERS.map(({ hosts: _h, build: _b, ...p }) => [
      p.id,
      frameAttributes({ ...p, src: "https://x" }, "").referrerpolicy,
    ]);
    expect(policies.filter(([, v]) => v === "strict-origin").map(([id]) => id)).toEqual([
      "youtube",
      "vimeo",
    ]);
    expect(policies.filter(([, v]) => v === "no-referrer")).toHaveLength(PROVIDERS.length - 2);
  });
});

describe("matchBlocks", () => {
  const p: Block = { tag: "P", embeds: [] };
  const card = (...embeds: string[]): Block => ({ tag: "FIGURE", embeds });
  const list = (...embeds: string[]): Block => ({ tag: "UL", embeds });

  it.each([
    ["text typed around it", [card("a")], [p, p, card("a"), p], [2]],
    ["an embed added before it", [card("a")], [card("b"), card("a")], [1]],
    ["removed", [card("a")], [p, card("b")], [-1]],
    ["another address", [card("a")], [card("a2")], [-1]],
    ["one of two removed", [card("a"), card("b")], [card("b")], [-1, 0]],
    ["the same embed twice", [card("a"), card("a")], [card("a"), p, card("a")], [0, 2]],
    ["one of the same two removed", [card("a"), card("a")], [card("a")], [0, -1]],
    [
      "swapped: only one can stay where it is",
      [card("a"), card("b")],
      [card("b"), card("a")],
      [1, -1],
    ],
    ["moved into a list", [card("a")], [list("a")], [-1]],
    ["in a list that changed", [list("a", "b")], [p, list("b", "c")], [1]],
    ["nothing left", [card("a")], [], [-1]],
  ] as [string, Block[], Block[], number[]][])("%s", (_, old, next, want) => {
    expect(matchBlocks(old, next)).toEqual(want);
  });
});

describe("frameAllowed", () => {
  const policy =
    "default-src 'self'; frame-ancestors 'none'; frame-src https://player.vimeo.com https://docs.google.com/spreadsheets/; img-src 'self'";
  it.each([
    [policy, "https://player.vimeo.com/video/76979871?dnt=1", true],
    [policy, "https://docs.google.com/spreadsheets/d/x/preview", true],
    [policy, "https://docs.google.com/document/d/x/preview", false],
    [policy, "https://www.youtube-nocookie.com/embed/M7lc1UVf-VE", false],
    ["default-src 'self'; frame-src 'none'", "https://player.vimeo.com/video/1", false],
    ["default-src 'self'", "https://player.vimeo.com/video/1", false],
  ])("%s | %s", (csp, src, want) => {
    expect(frameAllowed(csp, src)).toBe(want);
  });
});
