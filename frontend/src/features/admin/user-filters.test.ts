import { describe, expect, it } from "vitest";
import { userListQuery } from "@/lib/api/admin-users";
import {
  EMPTY_FILTER,
  isFiltered,
  selectionState,
  summarizeBulk,
  toApiFilter,
  toggleAllVisible,
  usersCount,
  visibleSelection,
} from "./user-filters";

describe("toApiFilter", () => {
  it("drops any and blank values", () => {
    expect(toApiFilter(EMPTY_FILTER)).toEqual({});
    expect(isFiltered(EMPTY_FILTER)).toBe(false);
    expect(isFiltered({ ...EMPTY_FILTER, q: "  " })).toBe(false);
  });

  it("keeps the chosen filters", () => {
    const f = {
      q: " ali ",
      status: "disabled",
      role: "3",
      group: "7",
      totp: "on",
      lastLogin: "90",
    } as const;
    expect(isFiltered(f)).toBe(true);
    expect(toApiFilter(f)).toEqual({
      q: "ali",
      status: "disabled",
      role_id: 3,
      group_id: 7,
      totp: "on",
      last_login: "90",
    });
  });

  it("ignores ids that are not positive integers", () => {
    expect(toApiFilter({ ...EMPTY_FILTER, role: "x", group: "0" })).toEqual({});
  });
});

describe("userListQuery", () => {
  it("builds the page query", () => {
    expect(userListQuery({}, null)).toBe("limit=100");
    expect(userListQuery({ q: "a b", status: "active" }, "12", 50)).toBe(
      "limit=50&cursor=12&q=a+b&status=active",
    );
  });

  it("maps the last-login choice", () => {
    expect(userListQuery({ last_login: "never" }, null)).toBe("limit=100&last_login=never");
    expect(userListQuery({ last_login: "30" }, null)).toBe("limit=100&inactive_days=30");
    expect(userListQuery({ role_id: 2, group_id: 5, totp: "off" }, null)).toBe(
      "limit=100&role_id=2&group_id=5&totp=off",
    );
  });
});

describe("selection", () => {
  const visible = [1, 2, 3];

  it("reports the header checkbox state", () => {
    expect(selectionState(new Set(), visible)).toBe(false);
    expect(selectionState(new Set([2]), visible)).toBe("indeterminate");
    expect(selectionState(new Set([1, 2, 3, 9]), visible)).toBe(true);
    expect(selectionState(new Set([9]), [])).toBe(false);
  });

  it("toggles the visible rows only", () => {
    expect([...toggleAllVisible(new Set([9]), visible)].sort()).toEqual([1, 2, 3, 9]);
    expect([...toggleAllVisible(new Set([1, 2, 3, 9]), visible)]).toEqual([9]);
    expect(visibleSelection(new Set([1, 9]), visible)).toEqual([1]);
  });
});

describe("summarizeBulk", () => {
  it("counts successes and names failures", () => {
    const names = new Map([
      [1, "admin"],
      [2, "alice"],
    ]);
    const s = summarizeBulk(
      [
        {
          id: 1,
          ok: false,
          error: "bad_request",
          message: "you can't do this to your own account here",
        },
        { id: 2, ok: true, error: null, message: null },
        { id: 9, ok: false, error: "not_found", message: null },
      ],
      names,
    );
    expect(s.done).toBe(1);
    expect(s.failed).toEqual([
      { id: 1, name: "admin", message: "you can't do this to your own account here" },
      { id: 9, name: "#9", message: "not_found" },
    ]);
    expect(usersCount(1)).toBe("1 user");
    expect(usersCount(2)).toBe("2 users");
  });
});
