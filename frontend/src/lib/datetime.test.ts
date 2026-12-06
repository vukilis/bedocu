import { describe, expect, it } from "vitest";
import { formatDate, formatDateTime, formatTime } from "./datetime";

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
});
