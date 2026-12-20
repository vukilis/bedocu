import { describe, expect, it } from "vitest";
import { monthShown, parseCalendarSearch, selectionOf, withMonth, withSelection } from "./search";

const now = new Date(2026, 11, 19, 12).getTime();

describe("calendar search", () => {
  it("parses and normalizes", () => {
    expect(parseCalendarSearch({ date: "2026-12-03" })).toEqual({ date: "2026-12-03" });
    expect(parseCalendarSearch({ from: "2026-12-07", to: "2026-12-01" })).toEqual({
      from: "2026-12-01",
      to: "2026-12-07",
    });
    expect(parseCalendarSearch({ from: "2026-12-03", to: "2026-12-03" })).toEqual({
      date: "2026-12-03",
    });
    expect(
      parseCalendarSearch({ date: "nope", month: "2026-13", field: "x", project: "-1" }),
    ).toEqual({});
    expect(parseCalendarSearch({ field: "modified", project: 4, month: "2026-11" })).toEqual({
      project: 4,
      month: "2026-11",
    });
  });

  it("defaults to today", () => {
    expect(selectionOf({}, now)).toEqual({ from: "2026-12-19", to: "2026-12-19" });
    expect(monthShown({}, now)).toBe("2026-12");
    expect(monthShown({ date: "2026-10-02" }, now)).toBe("2026-10");
    expect(monthShown({ date: "2026-10-02", month: "2026-12" }, now)).toBe("2026-12");
  });

  it("builds new params", () => {
    expect(
      withSelection(
        { date: "2026-12-01", project: 2 },
        { from: "2026-12-03", to: "2026-12-05" },
        "2026-12",
      ),
    ).toEqual({ from: "2026-12-03", to: "2026-12-05", project: 2 });
    expect(
      withSelection(
        { from: "2026-12-01", to: "2026-12-05" },
        { from: "2026-11-30", to: "2026-11-30" },
        "2026-12",
      ),
    ).toEqual({ date: "2026-11-30", month: "2026-12" });
    expect(withMonth({ date: "2026-12-03" }, "2027-01", now)).toEqual({
      date: "2026-12-03",
      month: "2027-01",
    });
    expect(withMonth({ date: "2026-12-03", month: "2027-01" }, "2026-12", now)).toEqual({
      date: "2026-12-03",
    });
  });
});
