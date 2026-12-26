import { describe, expect, it } from "vitest";
import { authorizePath, decodeQuery, encodeQuery, requestQuery } from "./query";

describe("encodeQuery", () => {
  it.each([
    "client_id=bdc_1&state=1e3&scope=me%3Aread+documents%3Aread",
    "state=%C5%A1%2B%2F%3D&x=%zz",
    "state=12345678901234567890&a=null&b=true",
    "",
  ])("keeps %s exactly", (query) => {
    const packed = encodeQuery(query);
    expect(packed).toMatch(/^[A-Za-z0-9_-]*$/);
    expect(decodeQuery(packed)).toBe(query);
  });
  it("is never a JSON value the router would rewrite", () => {
    for (let c = 0x21; c < 0x7f; c++) {
      const packed = encodeQuery(String.fromCharCode(c).repeat(4));
      expect(() => JSON.parse(packed)).toThrow();
    }
  });
  it("reads damaged input as nothing", () => {
    expect(decodeQuery("%%%")).toBe("");
  });
});

describe("requestQuery", () => {
  it("uses the router's copy without a cold visit", () => {
    expect(requestQuery("?client_id=a&state=b")).toBe("client_id=a&state=b");
    expect(requestQuery("")).toBe("");
  });
});

describe("authorizePath", () => {
  it("is a path the login page may return to", () => {
    expect(authorizePath("abc")).toBe("/oauth/authorize?params=abc");
  });
});
