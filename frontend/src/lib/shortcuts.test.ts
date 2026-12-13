import { describe, expect, it } from "vitest";
import {
  comboFromEvent,
  comboProblem,
  DEFAULT_SHORTCUTS,
  formatCombo,
  matchesCombo,
  parseCombo,
  resolveShortcuts,
  SHORTCUTS,
  shortcutOverrides,
} from "./shortcuts";

// jsdom's userAgent is not a Mac: Mod = Ctrl.
const ev = (
  code: string,
  mods: Partial<Record<"ctrlKey" | "metaKey" | "altKey" | "shiftKey", boolean>> = {},
) => ({ code, ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, ...mods });

describe("parseCombo", () => {
  it.each([
    ["Mod+B", { mod: true, alt: false, shift: false, key: "B", code: "KeyB" }],
    ["Mod+Alt+1", { mod: true, alt: true, shift: false, key: "1", code: "Digit1" }],
    ["Mod+Shift+.", { mod: true, alt: false, shift: true, key: ".", code: "Period" }],
    ["F2", { mod: false, alt: false, shift: false, key: "F2", code: "F2" }],
    ["E", { mod: false, alt: false, shift: false, key: "E", code: "KeyE" }],
  ])("%s", (combo, want) => {
    expect(parseCombo(combo)).toEqual(want);
  });
  it.each(["", "Mod+", "Shift+Mod+B", "Mod+b", "Ctrl+B", "Mod+Mod+B", "Mod+AB", "F13", "Mod++"])(
    "rejects %j",
    (combo) => {
      expect(parseCombo(combo)).toBeNull();
    },
  );
  it("parses every default", () => {
    for (const s of SHORTCUTS) expect(parseCombo(s.combo), s.id).not.toBeNull();
  });
});

describe("comboFromEvent / matchesCombo", () => {
  it.each([
    [ev("KeyB", { ctrlKey: true }), "Mod+B"],
    [ev("Digit7", { ctrlKey: true, shiftKey: true }), "Mod+Shift+7"],
    [ev("Period", { ctrlKey: true, shiftKey: true }), "Mod+Shift+."],
    [ev("KeyE"), "E"],
    [ev("F2"), "F2"],
    [ev("KeyB", { metaKey: true }), null],
    [ev("ControlLeft", { ctrlKey: true }), null],
    [ev("Enter"), null],
  ])("%j → %s", (e, want) => {
    expect(comboFromEvent(e)).toBe(want);
  });
  it("needs the exact modifiers", () => {
    expect(matchesCombo(ev("KeyB", { ctrlKey: true }), "Mod+B")).toBe(true);
    expect(matchesCombo(ev("KeyB", { ctrlKey: true, shiftKey: true }), "Mod+B")).toBe(false);
    expect(matchesCombo(ev("KeyB", { ctrlKey: true }), "")).toBe(false);
  });
});

describe("formatCombo", () => {
  it.each([
    ["Mod+Shift+X", false, "Ctrl+Shift+X"],
    ["Mod+Alt+1", true, "⌘⌥1"],
    ["F2", false, "F2"],
    ["", false, ""],
  ])("%s (mac %s) → %s", (combo, mac, want) => {
    expect(formatCombo(combo, mac)).toBe(want);
  });
});

describe("resolveShortcuts / shortcutOverrides", () => {
  it("applies valid overrides and ignores the rest", () => {
    const m = resolveShortcuts({ bold: "Mod+Shift+B", h1: "", italic: "nope", unknown: "F1" });
    expect(m.bold).toBe("Mod+Shift+B");
    expect(m.h1).toBe("");
    expect(m.italic).toBe("Mod+I");
    expect("unknown" in m).toBe(false);
    expect(shortcutOverrides(m)).toEqual({ bold: "Mod+Shift+B", h1: "" });
  });
  it("defaults have no overrides", () => {
    expect(shortcutOverrides(DEFAULT_SHORTCUTS)).toEqual({});
  });
});

describe("comboProblem", () => {
  it("refuses a clash in the same scope", () => {
    expect(comboProblem("italic", "Mod+B", DEFAULT_SHORTCUTS)).toMatch(/Bold/);
  });
  it("allows the same key in another scope", () => {
    expect(comboProblem("search", "Mod+I", DEFAULT_SHORTCUTS)).toBeNull();
  });
  it("needs a modifier where the user types", () => {
    expect(comboProblem("bold", "B", DEFAULT_SHORTCUTS)).toMatch(/plain key/);
    expect(comboProblem("bold", "F5", DEFAULT_SHORTCUTS)).toBeNull();
    expect(comboProblem("edit", "W", DEFAULT_SHORTCUTS)).toBeNull();
  });
  it("accepts turning a shortcut off", () => {
    expect(comboProblem("save", "", DEFAULT_SHORTCUTS)).toBeNull();
  });
});
