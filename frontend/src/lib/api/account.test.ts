import { describe, expect, it } from "vitest";
import { logExportUrl, logQuery } from "./account";

describe("log queries", () => {
  it("builds the list query", () => {
    expect(logQuery({}, null)).toBe("limit=50");
    expect(logQuery({ category: "auth", action: "login", user_id: 3 }, "c.1", 20)).toBe(
      "limit=20&category=auth&action=login&user_id=3&cursor=c.1",
    );
  });

  it("builds the export URL without paging", () => {
    expect(logExportUrl({})).toBe("/api/v1/admin/logs/export");
    expect(logExportUrl({ from: 1, to: 2, level: "warn", action: "login", category: "auth" })).toBe(
      "/api/v1/admin/logs/export?from=1&to=2&level=warn&category=auth&action=login",
    );
  });
});
