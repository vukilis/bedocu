import { describe, expect, it } from "vitest";
import {
  EMPTY_LOG_FILTER,
  isLogFiltered,
  type LogFilterState,
  logRangeInvalid,
  toLogFilter,
  updateLogFilter,
} from "./log-filter";

const state = (patch: Partial<LogFilterState>): LogFilterState => ({
  ...EMPTY_LOG_FILTER,
  ...patch,
});

describe("toLogFilter", () => {
  it("sends nothing for the empty state", () => {
    expect(toLogFilter(EMPTY_LOG_FILTER)).toEqual({});
    expect(isLogFiltered(EMPTY_LOG_FILTER)).toBe(false);
  });

  it("maps every control", () => {
    const f = toLogFilter(
      state({
        from: "2026-12-01",
        to: "2026-12-02",
        level: "warn",
        user: "7",
        action: "auth/login",
      }),
    );
    expect(f).toMatchObject({ level: "warn", category: "auth", action: "login", user_id: 7 });
    expect(f.from).toBe(new Date(2026, 11, 1).getTime());
    expect(f.to).toBe(new Date(2026, 11, 2, 23, 59, 59, 999).getTime());
  });

  it("ignores a malformed user", () => {
    expect(toLogFilter(state({ user: "abc" }))).toEqual({});
  });

  it("flags a reversed range", () => {
    expect(logRangeInvalid(state({ from: "2026-12-02", to: "2026-12-01" }))).toBe(true);
    expect(logRangeInvalid(state({ from: "2026-12-02" }))).toBe(false);
    expect(isLogFiltered(state({ from: "2026-12-02" }))).toBe(true);
  });
});

describe("updateLogFilter", () => {
  it("picks the area of an action", () => {
    expect(updateLogFilter(EMPTY_LOG_FILTER, { action: "document/create" })).toMatchObject({
      category: "document",
      action: "document/create",
    });
  });

  it("drops an action of another area", () => {
    const s = state({ category: "auth", action: "auth/login" });
    expect(updateLogFilter(s, { category: "document" }).action).toBe("all");
    expect(updateLogFilter(s, { category: "all" }).action).toBe("all");
    expect(updateLogFilter(s, { category: "auth" }).action).toBe("auth/login");
    expect(updateLogFilter(s, { level: "error" }).action).toBe("auth/login");
  });
});
