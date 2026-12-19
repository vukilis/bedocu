import { describe, expect, it } from "vitest";
import type { BlacklistRule } from "@/lib/api/types";
import {
  defaultAction,
  groupRules,
  hitLabel,
  parseBlacklistExport,
  patternProblem,
} from "./blacklist";

const rule = (id: number, kind: BlacklistRule["kind"], pattern: string): BlacklistRule => ({
  id,
  kind,
  pattern,
  is_regex: false,
  action: kind === "content" ? "flag" : "block",
  note: "",
  created_by: null,
  created_at: 0,
  updated_at: 0,
  hit_count: 0,
  last_hit_at: null,
});

describe("groupRules", () => {
  it("groups by kind in display order and sorts by pattern", () => {
    const groups = groupRules([
      rule(1, "content", "b"),
      rule(2, "email", "z.com"),
      rule(3, "content", "a"),
    ]);
    expect(groups.map(([k]) => k)).toEqual(["email", "username", "ip", "content"]);
    expect(groups[3]?.[1].map((r) => r.id)).toEqual([3, 1]);
    expect(groups[1]?.[1]).toEqual([]);
  });
});

describe("defaultAction", () => {
  it("blocks sign-up kinds and rejects content", () => {
    expect(defaultAction("email")).toBe("block");
    expect(defaultAction("ip")).toBe("block");
    expect(defaultAction("content")).toBe("reject");
  });
});

describe("patternProblem", () => {
  it.each([
    ["email", "", false, true],
    ["email", "example.com", false, false],
    ["email", "a b.com", false, true],
    ["username", "bad user", false, true],
    ["username", "bad user", true, false],
    ["ip", "203.0.113.0/24", false, false],
    ["ip", "2001:db8::1", false, false],
    ["ip", "localhost", false, true],
    ["content", "two words", false, false],
  ] as const)("%s %j regex=%s → problem=%s", (kind, pattern, isRegex, bad) => {
    expect(patternProblem(kind, pattern, isRegex) !== "").toBe(bad);
  });
});

describe("parseBlacklistExport", () => {
  it("reads an export", () => {
    expect(
      parseBlacklistExport(
        '{"version":1,"rules":[{"kind":"ip","pattern":"10.0.0.0/8","is_regex":false,"action":"block"}]}',
      ),
    ).toEqual({
      version: 1,
      rules: [{ kind: "ip", pattern: "10.0.0.0/8", is_regex: false, action: "block", note: "" }],
    });
  });
  it.each([
    ["nope", "The file is not JSON."],
    ['{"items":[]}', "The file is not a blacklist export (no rules list)."],
    ['{"version":2,"rules":[]}', "Unsupported export version."],
    ['{"version":1,"rules":[3]}', "A rule in the file is not an object."],
  ])("refuses %s", (text, msg) => {
    expect(parseBlacklistExport(text)).toBe(msg);
  });
});

describe("hitLabel", () => {
  it.each([
    [0, "No hits"],
    [1, "1 hit"],
    [12, "12 hits"],
  ])("%d", (n, want) => expect(hitLabel(n)).toBe(want));
});
