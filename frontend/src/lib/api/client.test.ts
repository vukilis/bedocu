import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, api } from "./client";

function mockFetch(res: Response) {
  const fn = vi.fn<typeof fetch>().mockResolvedValue(res);
  vi.stubGlobal("fetch", fn);
  return fn;
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("api client", () => {
  it("parses the JSON error envelope into ApiError", async () => {
    mockFetch(
      new Response(JSON.stringify({ error: { code: "not_found", message: "route not found" } }), {
        status: 404,
        headers: { "Content-Type": "application/json" },
      }),
    );
    const err = await api.get("nope").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 404, code: "not_found", message: "route not found" });
  });

  it("falls back to http_error for non-JSON errors", async () => {
    mockFetch(new Response("bad gateway", { status: 502, statusText: "Bad Gateway" }));
    await expect(api.get("x")).rejects.toMatchObject({ status: 502, code: "http_error" });
  });

  it("sends X-Requested-With only on mutating requests", async () => {
    const fetchMock = mockFetch(new Response(null, { status: 204 }));
    await api.get("a");
    await api.post("b", { x: 1 });

    const [getUrl, getInit] = fetchMock.mock.calls[0] ?? [];
    const [postUrl, postInit] = fetchMock.mock.calls[1] ?? [];
    expect(getUrl).toBe("/api/v1/a");
    expect(postUrl).toBe("/api/v1/b");
    expect(new Headers(getInit?.headers).has("X-Requested-With")).toBe(false);
    const postHeaders = new Headers(postInit?.headers);
    expect(postHeaders.get("X-Requested-With")).toBe("bedocu");
    expect(postHeaders.get("Content-Type")).toBe("application/json");
    expect(postInit?.body).toBe('{"x":1}');
    expect(postInit?.credentials).toBe("same-origin");
  });

  it("maps network failures to network_error", async () => {
    vi.stubGlobal("fetch", vi.fn<typeof fetch>().mockRejectedValue(new TypeError("failed")));
    await expect(api.get("x")).rejects.toMatchObject({ status: 0, code: "network_error" });
  });
});
