import { describe, expect, it } from "vitest";
import { avatarColor, initials } from "./avatar";

describe("initials", () => {
  it.each([
    ["admin", "AD"],
    ["Jane Doe", "JD"],
    ["jane.doe", "JD"],
    ["  x  ", "X"],
    ["", "?"],
    ["đorđe petrović", "ĐP"],
    ["Ana Maria Lopez", "AM"],
  ])("%j -> %s", (name, want) => {
    expect(initials(name)).toBe(want);
  });
});

describe("avatarColor", () => {
  it("is stable and case-insensitive", () => {
    expect(avatarColor("Admin")).toBe(avatarColor("admin"));
    expect(avatarColor("alice")).toMatch(/^bg-[a-z]+-700$/);
  });

  it("spreads names over several colors", () => {
    const names = ["admin", "alice", "bob", "carol", "dave", "erin", "frank", "grace"];
    expect(new Set(names.map(avatarColor)).size).toBeGreaterThan(3);
  });
});
