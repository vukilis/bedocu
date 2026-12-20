import { describe, expect, it } from "vitest";
import { suggestTags, tagSuggestTerm } from "./tree";

describe("tagSuggestTerm", () => {
  it.each([
    ["", null],
    ["lin", { start: 0, term: "lin", hash: false }],
    ["deploy #Li", { start: 7, term: "li", hash: true }],
    ["deploy #", { start: 7, term: "", hash: true }],
    ["deploy ", null],
    ["a#b", null],
    ["čćž", null],
  ])("%j", (q, want) => {
    expect(tagSuggestTerm(q)).toEqual(want);
  });
});

describe("suggestTags", () => {
  const tags = [
    { tag: "docker", count: 1 },
    { tag: "linux", count: 3 },
    { tag: "linux/arch", count: 1 },
    { tag: "ops/k8s/helm", count: 4 },
    { tag: "shell", count: 9 },
  ];
  it("ranks prefixes and segments before substrings", () => {
    expect(suggestTags(tags, "hel", 5).map((t) => t.tag)).toEqual(["ops/k8s/helm", "shell"]);
    expect(suggestTags(tags, "arch", 5).map((t) => t.tag)).toEqual(["linux/arch"]);
  });
  it("lists the most used tags for an empty term, without the excluded one", () => {
    expect(suggestTags(tags, "", 2, "shell").map((t) => t.tag)).toEqual(["ops/k8s/helm", "linux"]);
  });
});
