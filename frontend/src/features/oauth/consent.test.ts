import { describe, expect, it } from "vitest";
import { isWebUrl, redirectTarget, scopeLines } from "./consent";

describe("redirectTarget", () => {
  it.each([
    ["https://app.example.com/cb?x=1", "app.example.com", false],
    ["https://app.example.com:8443/cb", "app.example.com:8443", false],
    ["http://localhost:3000/cb", "localhost:3000", true],
    ["http://127.0.0.1/cb", "127.0.0.1", true],
    ["http://[::1]:3000/cb", "[::1]:3000", true],
    ["https://localhost.example.com/cb", "localhost.example.com", false],
    ["nonsense", "nonsense", false],
  ])("%s", (uri, host, local) => {
    expect(redirectTarget(uri)).toEqual({ host, local });
  });
});

describe("isWebUrl", () => {
  it.each([
    ["https://app.example.com/cb", true],
    ["http://localhost:3000/cb", true],
    ["javascript:alert(1)", false],
    ["//evil.example.com", false],
    ["", false],
  ])("%s", (url, want) => {
    expect(isWebUrl(url)).toBe(want);
  });
});

describe("scopeLines", () => {
  it("explains the scopes", () => {
    expect(scopeLines(["documents:write", "search:read"], [])).toEqual([
      {
        scope: "documents:write",
        label: "Notes",
        hint: "Content, versions, locks and backlinks",
        write: true,
        added: false,
      },
      {
        scope: "search:read",
        label: "Search",
        hint: "Full-text search with excerpts",
        write: false,
        added: false,
      },
    ]);
  });
  it("marks what the app didn't have", () => {
    const added = scopeLines(
      ["documents:read", "me:write", "search:read"],
      ["documents:write", "me:read"],
    ).map((l) => l.added);
    expect(added).toEqual([false, true, true]);
  });
});
