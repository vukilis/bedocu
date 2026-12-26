import { describe, expect, it } from "vitest";
import { allLevels, expiryAt, expiryOptions, scopesOf, scopeText } from "./api-keys";

const infos = [
  { resource: "documents", write: true },
  { resource: "search", write: false },
  { resource: "tags", write: true },
];

describe("scopesOf", () => {
  it("lists the picked scopes in the server's order", () => {
    expect(scopesOf(infos, { tags: "read", documents: "write", search: "none" })).toEqual([
      "documents:write",
      "tags:read",
    ]);
  });
  it("never asks for a write scope that doesn't exist", () => {
    expect(scopesOf(infos, { search: "write" })).toEqual(["search:read"]);
    expect(scopesOf(infos, allLevels(infos, "write"))).toEqual([
      "documents:write",
      "search:read",
      "tags:write",
    ]);
  });
  it("is empty without a choice", () => {
    expect(scopesOf(infos, {})).toEqual([]);
    expect(scopesOf(infos, allLevels(infos, "none"))).toEqual([]);
  });
});

describe("scopeText", () => {
  it.each([
    ["documents:write", "Notes: read & write"],
    ["search:read", "Search: read"],
    ["future:read", "future: read"],
  ])("%s → %s", (scope, want) => {
    expect(scopeText(scope)).toBe(want);
  });
});

describe("expiry", () => {
  it("offers only what the server allows, and no expiry", () => {
    expect(expiryOptions(365).map((o) => o.value)).toEqual([
      "7",
      "30",
      "90",
      "180",
      "365",
      "never",
    ]);
    expect(expiryOptions(30).map((o) => o.value)).toEqual(["7", "30", "never"]);
  });
  it("turns a choice into a date", () => {
    expect(expiryAt("never", 1000)).toBeNull();
    expect(expiryAt("7", 1000)).toBe(1000 + 7 * 86_400_000);
  });
});
