import { describe, expect, it } from "vitest";
import { dateInputToMs, formatDate, formatDateTime, formatRelative, formatTime } from "./datetime";

// Local time on purpose: the tests build the timestamp from local components.
const ms = new Date(2026, 2, 7, 14, 5).getTime();
const midnight = new Date(2026, 11, 31, 0, 9).getTime();

describe("datetime", () => {
  it.each([
    ["DD.MM.YYYY", "07.03.2026"],
    ["YYYY-MM-DD", "2026-03-07"],
    ["MM/DD/YYYY", "03/07/2026"],
  ])("formats dates as %s", (fmt, want) => {
    expect(formatDate(ms, fmt)).toBe(want);
  });

  it("formats times", () => {
    expect(formatTime(ms, "24h")).toBe("14:05");
    expect(formatTime(ms, "12h")).toBe("2:05 PM");
    expect(formatTime(midnight, "12h")).toBe("12:09 AM");
    expect(formatTime(midnight, "24h")).toBe("00:09");
  });

  it("combines both", () => {
    expect(formatDateTime(ms, { date_format: "YYYY-MM-DD", time_format: "12h" })).toBe(
      "2026-03-07 2:05 PM",
    );
    expect(formatDateTime(ms)).toBe("07.03.2026 14:05");
  });

  it.each([
    [0, "just now"],
    [-30_000, "just now"],
    [-5 * 60_000, "5 minutes ago"],
    [-3 * 3600_000, "3 hours ago"],
    [-24 * 3600_000, "yesterday"],
    [-3 * 24 * 3600_000, "3 days ago"],
    [-14 * 24 * 3600_000, "2 weeks ago"],
    [-400 * 24 * 3600_000, "last year"],
    [2 * 3600_000, "in 2 hours"],
  ])("formats %d ms relative to now", (delta, want) => {
    const now = 1_800_000_000_000;
    expect(formatRelative(now + delta, now)).toBe(want);
  });

  it("converts date inputs to local day bounds", () => {
    expect(dateInputToMs("2026-03-07")).toBe(new Date(2026, 2, 7).getTime());
    expect(dateInputToMs("2026-03-07", true)).toBe(new Date(2026, 2, 7, 23, 59, 59, 999).getTime());
    expect(dateInputToMs("")).toBeUndefined();
    expect(dateInputToMs("07.03.2026")).toBeUndefined();
  });
});
