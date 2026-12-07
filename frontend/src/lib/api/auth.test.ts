import { afterEach, describe, expect, it, vi } from "vitest";
import { fetchMe, safeRedirect } from "./auth";
import type { User } from "./types";

afterEach(() => {
  vi.unstubAllGlobals();
});

function jsonResponse(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("fetchMe", () => {
  it("returns the user", async () => {
    const user: User = {
      id: 1,
      username: "admin",
      email: "",
      display_name: "admin",
      roles: ["admin"],
      is_admin: true,
      avatar_url: null,
    };
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(jsonResponse(200, { user }));
    vi.stubGlobal("fetch", fetchMock);
    await expect(fetchMe()).resolves.toEqual(user);
    expect(String(fetchMock.mock.calls[0]?.[0])).toContain("/api/v1/auth/session");
  });

  it("returns null when logged out", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>().mockResolvedValue(jsonResponse(200, { user: null })),
    );
    await expect(fetchMe()).resolves.toBeNull();
  });

  it("maps 401 to null", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn<typeof fetch>()
        .mockResolvedValue(jsonResponse(401, { error: { code: "unauthorized", message: "x" } })),
    );
    await expect(fetchMe()).resolves.toBeNull();
  });

  it("rethrows other errors", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn<typeof fetch>()
        .mockResolvedValue(jsonResponse(500, { error: { code: "internal", message: "x" } })),
    );
    await expect(fetchMe()).rejects.toMatchObject({ status: 500 });
  });
});

describe("safeRedirect", () => {
  it.each([
    ["/docs/1?x=2", "/docs/1?x=2"],
    ["/", "/"],
    [undefined, "/"],
    [42, "/"],
    ["", "/"],
    ["//evil.example", "/"],
    ["/\\evil.example", "/"],
    ["https://evil.example", "/"],
    ["javascript:alert(1)", "/"],
    ["/login?redirect=/x", "/"],
  ])("%s -> %s", (input, want) => {
    expect(safeRedirect(input)).toBe(want);
  });
});
