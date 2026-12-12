import { describe, expect, it } from "vitest";
import { emojiQueryAt, emojiSuggestions, findEmojis } from "./emoji";
import { createMarkdown, renderMarkdown } from "./markdown";

const known = new Map([
  ["party", "/api/v1/emojis/party?v=1"],
  ["+1", "/api/v1/emojis/+1?v=2"],
  ["ship_it", "/api/v1/emojis/ship_it?v=3"],
]);

describe("findEmojis", () => {
  it.each([
    ["no codes", []],
    [":party:", [{ start: 0, end: 7, name: "party" }]],
    [
      "a :+1: b :ship_it:",
      [
        { start: 2, end: 6, name: "+1" },
        { start: 9, end: 18, name: "ship_it" },
      ],
    ],
    [":unknown:", []],
    // The closing ":" of an unknown code may open a known one.
    [":x:party:", [{ start: 2, end: 9, name: "party" }]],
    [":Party:", []],
  ])("%j", (text, want) => {
    expect(findEmojis(text, known)).toEqual(want);
  });

  it("finds nothing without emojis", () => {
    expect(findEmojis(":party:", new Map())).toEqual([]);
  });
});

describe("rendering", () => {
  const md = createMarkdown();
  const render = (src: string, emojis = known) =>
    renderMarkdown(md, src, { projectId: 1, dir: "", emojis });

  it("renders known emojis as images", () => {
    expect(render("Done :party:!")).toBe(
      '<p>Done <img class="emoji" src="/api/v1/emojis/party?v=1" alt=":party:" title=":party:">!</p>\n',
    );
  });

  it("leaves unknown names, code and link text alone", () => {
    const html = render(":nope: `:party:` [:party:](x.html)\n\n```\n:party:\n```");
    expect(html).not.toContain("<img");
    expect(html).toContain(":nope:");
  });

  it("renders inside emphasis and headings", () => {
    expect(render("# Hi :+1:")).toContain('<img class="emoji" src="/api/v1/emojis/+1?v=2"');
    expect(render("*:party:*")).toContain('<em><img class="emoji"');
  });

  it("is plain text without an emoji map", () => {
    expect(renderMarkdown(md, ":party:", { projectId: 1, dir: "" })).toBe("<p>:party:</p>\n");
  });
});

describe("emojiQueryAt", () => {
  it.each([
    [":p", { start: 0, query: "p" }],
    ["hi :par", { start: 3, query: "par" }],
    ["(:+", { start: 1, query: "+" }],
    [":", null],
    ["hi :", null],
    ["12:30", null],
    ["http://x", null],
    ["a:b", null],
    [":party: x", null],
    ["::p", null],
  ])("%j", (text, want) => {
    expect(emojiQueryAt(text)).toEqual(want);
  });
});

describe("emojiSuggestions", () => {
  const list = [...known]
    .map(([name, url]) => ({ name, url }))
    .concat([
      { name: "parrot", url: "/p" },
      { name: "deploy_party", url: "/d" },
    ]);

  it("lists names that start with the query first", () => {
    expect(emojiSuggestions(list, "par").map((s) => s.name)).toEqual([
      "parrot",
      "party",
      "deploy_party",
    ]);
  });

  it("builds the label and inserted text", () => {
    expect(emojiSuggestions(list, "ship")).toEqual([
      {
        name: "ship_it",
        label: ":ship_it:",
        insertText: ":ship_it: ",
        url: "/api/v1/emojis/ship_it?v=3",
      },
    ]);
  });

  it("limits the result", () => {
    expect(emojiSuggestions(list, "", 2)).toHaveLength(2);
  });
});
