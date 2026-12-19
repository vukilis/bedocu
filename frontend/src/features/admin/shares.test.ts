import { describe, expect, it } from "vitest";
import type { AdminShare } from "@/lib/api/types";
import { dateExpiry, filterShares, presetExpiry, shareFilterOptions, toDateInput } from "./shares";

const share = (
  id: number,
  title: string,
  projectId: number,
  project: string,
  creator: { id: number; username: string } | null,
): AdminShare => ({
  id,
  document_id: id,
  token: "t",
  url: "u",
  created_at: 0,
  expires_at: null,
  created_by: creator,
  document_title: title,
  project_id: projectId,
  project_name: project,
  revoked_at: null,
  status: "live",
});

const list = [
  share(1, "Install guide", 1, "Docs", { id: 7, username: "alice" }),
  share(2, "Plan", 2, "Ops", { id: 8, username: "bob" }),
  share(3, "Notes", 1, "Docs", null),
];

describe("filterShares", () => {
  it.each([
    [{ q: "", projectId: 0, creatorId: 0 }, [1, 2, 3]],
    [{ q: "GUIDE", projectId: 0, creatorId: 0 }, [1]],
    [{ q: "ops", projectId: 0, creatorId: 0 }, [2]],
    [{ q: "bob", projectId: 0, creatorId: 0 }, [2]],
    [{ q: "", projectId: 1, creatorId: 0 }, [1, 3]],
    [{ q: "", projectId: 0, creatorId: 7 }, [1]],
    [{ q: "", projectId: 0, creatorId: -1 }, [3]],
    [{ q: "plan", projectId: 1, creatorId: 0 }, []],
  ])("%j", (f, ids) => {
    expect(filterShares(list, f).map((s) => s.id)).toEqual(ids);
  });
});

describe("shareFilterOptions", () => {
  it("lists distinct projects and creators by name", () => {
    expect(shareFilterOptions(list)).toEqual({
      projects: [
        { id: 1, label: "Docs" },
        { id: 2, label: "Ops" },
      ],
      creators: [
        { id: 7, label: "alice" },
        { id: 8, label: "bob" },
        { id: -1, label: "deleted user" },
      ],
    });
  });
});

describe("expiry", () => {
  const now = new Date(2026, 11, 18, 12, 0).getTime();
  it("presets count days from now; 0 is never", () => {
    expect(presetExpiry(7, now)).toBe(now + 7 * 24 * 60 * 60 * 1000);
    expect(presetExpiry(0, now)).toBeNull();
  });
  it("a date expires at the end of that local day and must be in the future", () => {
    expect(dateExpiry("2026-12-20", now)).toBe(new Date(2026, 11, 20, 23, 59, 59, 999).getTime());
    expect(dateExpiry("2026-12-18", now)).toBe(new Date(2026, 11, 18, 23, 59, 59, 999).getTime());
    expect(dateExpiry("2026-12-17", now)).toBe("Pick a date in the future.");
    expect(dateExpiry("", now)).toBe("Pick a date.");
  });
  it("formats a date input value", () => {
    expect(toDateInput(new Date(2026, 0, 5, 23, 0).getTime())).toBe("2026-01-05");
  });
});
