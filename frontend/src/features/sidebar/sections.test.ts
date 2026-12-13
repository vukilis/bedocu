import { describe, expect, it } from "vitest";
import { SETTINGS_FOOTER_TAB, SETTINGS_NAV, SETTINGS_SECTIONS, sectionAreaOf } from "./sections";

describe("sectionAreaOf", () => {
  it.each([
    ["/settings", "settings"],
    ["/settings/", "settings"],
    ["/admin", "admin"],
    ["/", null],
    ["/archive", null],
    ["/docs/settings", null],
    ["/administrator", null],
  ])("%s → %s", (path, want) => {
    expect(sectionAreaOf(path)).toBe(want);
  });
});

describe("SETTINGS_NAV", () => {
  it("lists every settings tab exactly once, About as the footer", () => {
    const tabs = [...SETTINGS_NAV.flatMap((g) => g.tabs), SETTINGS_FOOTER_TAB];
    expect([...tabs].sort()).toEqual(SETTINGS_SECTIONS.map((s) => s.value).sort());
  });
});
