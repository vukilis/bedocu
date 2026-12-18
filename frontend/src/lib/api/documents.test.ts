import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, api } from "./client";
import { conflictCurrent, contentBlockedMessage } from "./documents";
import { fetchProjectDocuments } from "./projects";

afterEach(() => {
  vi.unstubAllGlobals();
});

function jsonResponse(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

const doc = {
  id: 7,
  project_id: 1,
  title: "T",
  slug: "t",
  version: 3,
  updated_at: 1,
  updated_by: null,
  content: "theirs",
  created_at: 1,
  created_by: null,
  missing: false,
};

describe("conflictCurrent", () => {
  it("extracts the server document from a 409", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn<typeof fetch>()
        .mockResolvedValue(
          jsonResponse(409, { error: { code: "version_conflict", message: "x" }, current: doc }),
        ),
    );
    const err = await api.put("documents/7", {}).catch((e: unknown) => e);
    expect(conflictCurrent(err)).toEqual(doc);
  });

  it("returns null for other errors", () => {
    expect(conflictCurrent(new ApiError(404, "not_found", "x"))).toBeNull();
    expect(conflictCurrent(new Error("x"))).toBeNull();
  });
});

describe("contentBlockedMessage", () => {
  it("returns the server's message for a 422 content_blocked", () => {
    const err = new ApiError(422, "content_blocked", 'The note contains "secret".');
    expect(contentBlockedMessage(err)).toBe('The note contains "secret".');
  });

  it("falls back when the message is empty", () => {
    expect(contentBlockedMessage(new ApiError(422, "content_blocked", ""))).toMatch(/not allowed/);
  });

  it("returns null for other errors", () => {
    expect(contentBlockedMessage(new ApiError(409, "version_conflict", "x"))).toBeNull();
    expect(contentBlockedMessage(new Error("x"))).toBeNull();
  });
});

describe("fetchProjectDocuments", () => {
  it("follows next_cursor until the last page", async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(jsonResponse(200, { items: [{ id: 1 }], next_cursor: "c1" }))
      .mockResolvedValueOnce(jsonResponse(200, { items: [{ id: 2 }], next_cursor: null }));
    vi.stubGlobal("fetch", fetchMock);
    const docs = await fetchProjectDocuments(5);
    expect(docs.map((d) => d.id)).toEqual([1, 2]);
    expect(String(fetchMock.mock.calls[1]?.[0])).toBe(
      "/api/v1/projects/5/documents?limit=100&cursor=c1",
    );
  });
});
