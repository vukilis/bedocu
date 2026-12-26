import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  fetchMe,
  isTotpRequired,
  magicLinkToken,
  normalizeCode,
  normalizeRecoveryCode,
  parseAuthMessage,
  safeRedirect,
  sessionUser,
  ssoProviderId,
  ssoStartUrl,
  stashReturnTo,
  takeReturnTo,
} from "./auth";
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
      email_verified: false,
      display_name: "admin",
      roles: ["admin"],
      is_admin: true,
      avatar_url: null,
      has_password: true,
      must_change_password: false,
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
    ["/signup?redirect=/x", "/"],
  ])("%s -> %s", (input, want) => {
    expect(safeRedirect(input)).toBe(want);
  });
});

describe("normalizeCode", () => {
  it.each([
    ["123456", "123456"],
    ["123 456", "123456"],
    ["Code: 123-456\n", "123456"],
    ["12345678", "123456"],
    ["abc", ""],
  ])("%j → %j", (input, want) => {
    expect(normalizeCode(input)).toBe(want);
  });
});

describe("magicLinkToken", () => {
  it.each([
    ["#abcDEF_123-x", "abcDEF_123-x"],
    ["abc", "abc"],
    ["", ""],
    ["#", ""],
    ["#a b", ""],
    ["#a&b=c", ""],
  ])("%j → %j", (hash, want) => {
    expect(magicLinkToken(hash)).toBe(want);
  });
});

describe("ssoStartUrl", () => {
  it("builds the start URL", () => {
    expect(ssoStartUrl(3)).toBe("/api/v1/auth/sso/3/start");
    expect(ssoStartUrl(12, { redirect: "/", popup: true })).toBe(
      "/api/v1/auth/sso/12/start?redirect=%2F&popup=1",
    );
    expect(ssoStartUrl(1, { link: true, redirect: "/settings?tab=security" })).toBe(
      "/api/v1/auth/sso/1/start?redirect=%2Fsettings%3Ftab%3Dsecurity&link=1",
    );
    expect(
      ssoStartUrl(2, { loginHint: "a+b@gmail.com", redirect: "/docs/x?edit=true", popup: true }),
    ).toBe(
      "/api/v1/auth/sso/2/start?login_hint=a%2Bb%40gmail.com&redirect=%2Fdocs%2Fx%3Fedit%3Dtrue&popup=1",
    );
  });
});

describe("ssoProviderId", () => {
  it.each([
    ["sso:1", 1],
    ["sso:42", 42],
    ["sso:0", null],
    ["sso:", null],
    ["sso:1x", null],
    ["google", null],
  ])("%s → %s", (id, want) => {
    expect(ssoProviderId(id)).toBe(want);
  });
});

describe("parseAuthMessage", () => {
  it.each([
    [{ status: "ok" }, { status: "ok" }],
    [{ status: "ok", error: "" }, { status: "ok" }],
    [
      { status: "error", error: "no_account" },
      { status: "error", error: "no_account" },
    ],
    [{ status: "error" }, { status: "error" }],
    [{ status: "maybe" }, null],
    ["ok", null],
    [null, null],
  ])("%j", (data, want) => {
    expect(parseAuthMessage(data)).toEqual(want);
  });
});

describe("two-factor answers", () => {
  const user = { id: 1, username: "ana" } as User;

  it("recognises totp_required", () => {
    expect(isTotpRequired({ totp_required: true })).toBe(true);
    expect(isTotpRequired({ totp_required: false })).toBe(false);
    expect(isTotpRequired(user)).toBe(false);
    expect(isTotpRequired(null)).toBe(false);
  });

  it("finds the user in each answer shape", () => {
    expect(sessionUser(user)).toBe(user);
    expect(sessionUser({ user, confirm_required: false })).toBe(user);
    expect(sessionUser({ user: null, confirm_required: true })).toBeNull();
    expect(sessionUser({ totp_required: true })).toBeNull();
    expect(sessionUser(undefined)).toBeNull();
  });

  it("normalizes recovery codes", () => {
    expect(normalizeRecoveryCode(" ABCDE-12345 ")).toBe("abcde12345");
    expect(normalizeRecoveryCode("abcde 12345")).toBe("abcde12345");
  });
});

describe("stashReturnTo", () => {
  const store = new Map<string, string>();
  beforeEach(() => {
    store.clear();
    vi.useFakeTimers();
    vi.stubGlobal("localStorage", {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
      removeItem: (k: string) => void store.delete(k),
    });
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("gives the target back once", () => {
    stashReturnTo("/oauth/authorize?params=abc");
    expect(takeReturnTo()).toBe("/oauth/authorize?params=abc");
    expect(takeReturnTo()).toBe("/");
  });
  it("forgets it for a plain login and after an hour", () => {
    stashReturnTo("/docs/plan");
    stashReturnTo("/");
    expect(takeReturnTo()).toBe("/");
    stashReturnTo("/docs/plan");
    vi.advanceTimersByTime(60 * 60_000);
    expect(takeReturnTo()).toBe("/");
  });
  it("never leaves the site", () => {
    store.set("bedocu:return-to", JSON.stringify({ target: "//evil.example", at: Date.now() }));
    expect(takeReturnTo()).toBe("/");
    store.set("bedocu:return-to", "nonsense");
    expect(takeReturnTo()).toBe("/");
  });
});
