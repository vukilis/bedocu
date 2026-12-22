import { describe, expect, it } from "vitest";
import { fillPlaceholders, hasPlaceholder, notePlaceholders } from "./placeholders";

describe("fillPlaceholders", () => {
  const all = {
    title: "Release 2.3",
    date: "11.12.2026",
    time: "14:05",
    author: "ana",
    project: "Platform",
  };

  it.each([
    ["", ""],
    ["no placeholders", "no placeholders"],
    ["# {{title}}", "# Release 2.3"],
    ["{{ date }} {{time}}", "11.12.2026 14:05"],
    ["by {{author}} in {{project}}", "by ana in Platform"],
    ["{{title}} / {{title}}", "Release 2.3 / Release 2.3"],
    ["{{unknown}} {{Title}} {title}", "{{unknown}} {{Title}} {title}"],
  ])("%j", (src, want) => {
    expect(fillPlaceholders(src, all)).toBe(want);
  });

  it("leaves placeholders without a value", () => {
    expect(fillPlaceholders("# {{title}} · {{date}}", { date: "2026-12-11" })).toBe(
      "# {{title}} · 2026-12-11",
    );
  });

  it("does not expand $ patterns in values", () => {
    expect(fillPlaceholders("{{title}}", { title: "$& costs $1" })).toBe("$& costs $1");
  });
});

describe("hasPlaceholder", () => {
  it("finds only the named placeholders", () => {
    expect(hasPlaceholder("# {{ title }}", ["title"])).toBe(true);
    expect(hasPlaceholder("# {{date}}", ["title", "project"])).toBe(false);
  });
});

describe("notePlaceholders", () => {
  it.each([
    ["Plan", "Platform", "# Plan in Platform"],
    ["  Plan  ", "Platform", "# Plan in Platform"],
    ["   ", "Platform", "# Untitled in Platform"],
    ["Plan", undefined, "# Plan in {{project}}"],
  ])("%j / %j", (title, project, want) => {
    expect(fillPlaceholders("# {{title}} in {{project}}", notePlaceholders(title, project))).toBe(
      want,
    );
  });
});
