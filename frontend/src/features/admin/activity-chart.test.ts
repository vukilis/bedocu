import { describe, expect, it } from "vitest";
import type { AdminActivityDay } from "@/lib/api/types";
import { barPath, formatDay, lastDays, layoutBars, niceMax, total } from "./activity-chart";

const day = (d: string, sign_ins = 0, created = 0, edited = 0): AdminActivityDay => ({
  day: d,
  sign_ins,
  created,
  edited,
});

describe("activity chart", () => {
  it.each([
    [0, 1],
    [1, 1],
    [3, 5],
    [5, 5],
    [7, 10],
    [11, 20],
    [120, 200],
    [501, 1000],
  ])("niceMax(%i) = %i", (max, want) => {
    expect(niceMax(max)).toBe(want);
  });

  it("keeps the last days and sums them", () => {
    const days = [day("2026-12-01", 1), day("2026-12-02", 2), day("2026-12-03", 3)];
    expect(lastDays(days, 2).map((d) => d.day)).toEqual(["2026-12-02", "2026-12-03"]);
    expect(lastDays(days, 30)).toHaveLength(3);
    expect(total(days, "sign_ins")).toBe(6);
    expect(total(days, "edited")).toBe(0);
  });

  it("lays bars out in equal slots scaled to the nice top", () => {
    const bars = layoutBars([0, 5, 10], 100, 50, 5);
    expect(bars.map((b) => b.w)).toEqual([30, 30, 30]);
    expect(bars.map((b) => b.x)).toEqual([0, 35, 70]);
    expect(bars.map((b) => b.h)).toEqual([0, 25, 50]);
    expect(bars.map((b) => b.y)).toEqual([50, 25, 0]);
    expect(layoutBars([], 100, 50)).toEqual([]);
    // All zeros: nothing is drawn, no division by zero.
    expect(layoutBars([0, 0], 10, 10, 0).every((b) => b.h === 0)).toBe(true);
  });

  it("rounds only the top corners", () => {
    expect(barPath({ x: 0, y: 0, w: 10, h: 0 })).toBe("");
    const p = barPath({ x: 0, y: 10, w: 10, h: 20 }, 4);
    expect(p.startsWith("M0,30 V14 Q0,10 4,10 H6 Q10,10 10,14 V30")).toBe(true);
    // A short bar clips the radius to its height.
    expect(barPath({ x: 0, y: 29, w: 10, h: 1 }, 4)).toContain("V30 Q0,29 1,29");
  });

  it("formats UTC days", () => {
    expect(formatDay("2026-12-18")).toMatch(/18/);
    expect(formatDay("nope")).toBe("nope");
  });
});
