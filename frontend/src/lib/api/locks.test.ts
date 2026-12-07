import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "./client";
import { LOCK_TOKEN_HEADER, lockHolder, newLockToken, releaseLock } from "./locks";

afterEach(() => {
  vi.unstubAllGlobals();
});

const lock = { user: { id: 2, username: "ana" }, since: 1, expires_at: 2 };

describe("lockHolder", () => {
  it("returns the holder of a 423 document_locked error", () => {
    const err = new ApiError(423, "document_locked", "ana is editing this note", {
      error: { code: "document_locked", message: "" },
      lock,
    });
    expect(lockHolder(err)).toEqual(lock);
  });

  it("is null for other errors", () => {
    expect(lockHolder(new ApiError(409, "version_conflict", "", { lock }))).toBeNull();
    expect(lockHolder(new Error("x"))).toBeNull();
  });
});

describe("newLockToken", () => {
  it("makes distinct 32-character hex tokens", () => {
    const a = newLockToken();
    expect(a).toMatch(/^[0-9a-f]{32}$/);
    expect(newLockToken()).not.toBe(a);
  });
});

describe("releaseLock", () => {
  it("sends the token in a keepalive DELETE", async () => {
    const fetchMock = vi.fn(async () => new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetchMock);
    await releaseLock(7, "tok");
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("/api/v1/documents/7/lock");
    expect(init.method).toBe("DELETE");
    expect(init.keepalive).toBe(true);
    expect(new Headers(init.headers).get(LOCK_TOKEN_HEADER)).toBe("tok");
  });
});
