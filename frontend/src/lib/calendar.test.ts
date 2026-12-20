import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
import {
  addDays,
  addMonths,
  addMonthsToMonth,
  dayKey,
  dayLabel,
  isDayKey,
  isMonthKey,
  monthGrid,
  monthLabel,
  moveFocus,
  normalizeRange,
  rangeLength,
  rangeToMs,
  weekdayNames,
} from "./calendar";

// A zone with DST (last Sunday of March / October), so day lengths vary.
beforeAll(() => {
  vi.stubEnv("TZ", "Europe/Belgrade");
});
afterAll(() => {
  vi.unstubAllEnvs();
});

describe("day keys", () => {
  it("validates", () => {
    expect(isDayKey("2026-12-03")).toBe(true);
    expect(isDayKey("2026-02-29")).toBe(false);
    expect(isDayKey("2028-02-29")).toBe(true);
    expect(isDayKey("2026-13-01")).toBe(false);
    expect(isDayKey("2026-1-01")).toBe(false);
    expect(isDayKey(42)).toBe(false);
    expect(isMonthKey("2026-12")).toBe(true);
    expect(isMonthKey("2026-00")).toBe(false);
  });

  it("adds days across month, year and DST boundaries", () => {
    expect(addDays("2026-12-31", 1)).toBe("2027-01-01");
    expect(addDays("2026-03-01", -1)).toBe("2026-02-28");
    expect(addDays("2026-03-28", 1)).toBe("2026-03-29");
    expect(addDays("2026-03-29", 1)).toBe("2026-03-30");
    expect(addDays("2026-10-25", 1)).toBe("2026-10-26");
    expect(addDays("2026-10-24", 2)).toBe("2026-10-26");
  });

  it("adds months, clamping the day", () => {
    expect(addMonths("2026-01-31", 1)).toBe("2026-02-28");
    expect(addMonths("2026-03-31", -1)).toBe("2026-02-28");
    expect(addMonths("2026-12-15", 1)).toBe("2027-01-15");
    expect(addMonthsToMonth("2026-01", -1)).toBe("2025-12");
  });

  it("labels", () => {
    expect(monthLabel("2026-12")).toBe("December 2026");
    expect(dayLabel("2026-12-03")).toBe("Thursday, 3 December 2026");
    expect(weekdayNames("monday").map((d) => d.short)[0]).toBe("Mon");
    expect(weekdayNames("sunday").map((d) => d.short)[6]).toBe("Sat");
  });
});

describe("monthGrid", () => {
  it("starts on Monday", () => {
    const g = monthGrid("2026-12", "monday");
    expect(g).toHaveLength(42);
    // 1 December 2026 is a Tuesday.
    expect(g[0]).toBe("2026-11-30");
    expect(g[1]).toBe("2026-12-01");
    expect(g[41]).toBe("2027-01-10");
  });

  it("starts on Sunday", () => {
    const g = monthGrid("2026-12", "sunday");
    expect(g[0]).toBe("2026-11-29");
    expect(g[2]).toBe("2026-12-01");
  });

  it("puts a month starting on the week's first day in the first row", () => {
    // 1 June 2026 is a Monday, 1 November 2026 a Sunday.
    expect(monthGrid("2026-06", "monday")[0]).toBe("2026-06-01");
    expect(monthGrid("2026-11", "sunday")[0]).toBe("2026-11-01");
  });

  it.each(["2026-03", "2026-10"])("has 42 distinct consecutive days in DST month %s", (m) => {
    const g = monthGrid(m, "monday");
    expect(new Set(g).size).toBe(42);
    for (let i = 1; i < g.length; i++) expect(g[i]).toBe(addDays(g[i - 1] as string, 1));
  });
});

describe("ranges", () => {
  it("normalizes", () => {
    expect(normalizeRange("2026-12-07", "2026-12-01")).toEqual({
      from: "2026-12-01",
      to: "2026-12-07",
    });
    expect(normalizeRange("2026-12-01", "2026-12-01")).toEqual({
      from: "2026-12-01",
      to: "2026-12-01",
    });
  });

  it("counts days across DST", () => {
    expect(rangeLength({ from: "2026-03-28", to: "2026-03-30" })).toBe(3);
    expect(rangeLength({ from: "2026-12-01", to: "2026-12-01" })).toBe(1);
  });

  it("maps to local midnights", () => {
    const r = rangeToMs({ from: "2026-12-03", to: "2026-12-03" });
    expect(r.from).toBe(new Date(2026, 11, 3).getTime());
    expect(r.to - r.from).toBe(24 * 3600_000);
    expect(dayKey(r.from)).toBe("2026-12-03");
  });

  it("has a 23-hour spring and a 25-hour autumn day", () => {
    const spring = rangeToMs({ from: "2026-03-29", to: "2026-03-29" });
    expect(spring.to - spring.from).toBe(23 * 3600_000);
    const autumn = rangeToMs({ from: "2026-10-25", to: "2026-10-25" });
    expect(autumn.to - autumn.from).toBe(25 * 3600_000);
  });
});

describe("moveFocus", () => {
  it.each([
    ["ArrowLeft", "2026-12-02"],
    ["ArrowRight", "2026-12-04"],
    ["ArrowUp", "2026-11-26"],
    ["ArrowDown", "2026-12-10"],
    ["PageUp", "2026-11-03"],
    ["PageDown", "2027-01-03"],
    // Thursday 3 December 2026; week Monday 30 Nov – Sunday 6 Dec.
    ["Home", "2026-11-30"],
    ["End", "2026-12-06"],
    ["Tab", undefined],
  ])("%s", (key, want) => {
    expect(moveFocus("2026-12-03", key, "monday")).toBe(want);
  });

  it("uses the week start for Home/End", () => {
    expect(moveFocus("2026-12-03", "Home", "sunday")).toBe("2026-11-29");
    expect(moveFocus("2026-12-03", "End", "sunday")).toBe("2026-12-05");
  });
});
