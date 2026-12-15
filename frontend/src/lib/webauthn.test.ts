import { describe, expect, it } from "vitest";
import {
  type CredentialLike,
  credentialToJSON,
  defaultPasskeyName,
  fromBase64url,
  isCancelError,
  PasskeyCancelled,
  parseCreationOptions,
  parseRequestOptions,
  toBase64url,
  unwrapOptions,
} from "./webauthn";

const bytes = (...b: number[]) => new Uint8Array(b).buffer;

describe("base64url", () => {
  it("round-trips bytes without padding and with url-safe characters", () => {
    const buf = bytes(0xfb, 0xff, 0xbf, 0x00, 0x01);
    const s = toBase64url(buf);
    expect(s).toBe("-_-_AAE");
    expect(new Uint8Array(fromBase64url(s))).toEqual(new Uint8Array(buf));
  });

  it("accepts padded and plain base64", () => {
    expect(new Uint8Array(fromBase64url("AQI="))).toEqual(new Uint8Array([1, 2]));
    expect(new Uint8Array(fromBase64url("+/8"))).toEqual(new Uint8Array([0xfb, 0xff]));
  });

  it("encodes a view of part of a buffer", () => {
    const view = new Uint8Array([9, 1, 2, 9]).subarray(1, 3);
    expect(toBase64url(view)).toBe("AQI");
  });

  it("handles empty input", () => {
    expect(toBase64url(new ArrayBuffer(0))).toBe("");
    expect(fromBase64url("").byteLength).toBe(0);
  });
});

describe("unwrapOptions", () => {
  it("takes publicKey when the server wraps the options", () => {
    expect(unwrapOptions({ publicKey: { challenge: "x" } })).toEqual({ challenge: "x" });
    expect(unwrapOptions({ challenge: "y" })).toEqual({ challenge: "y" });
  });
});

describe("parse options", () => {
  it("decodes the binary fields of creation options", () => {
    const o = parseCreationOptions({
      rp: { name: "bedocu", id: "localhost" },
      user: { id: "AAAAAAAAAAE", name: "ana", displayName: "Ana" },
      challenge: "AQID",
      pubKeyCredParams: [{ type: "public-key", alg: -7 }],
      excludeCredentials: [{ type: "public-key", id: "BAU", transports: ["internal"] }],
      authenticatorSelection: { residentKey: "required" },
    });
    expect(new Uint8Array(o.challenge as ArrayBuffer)).toEqual(new Uint8Array([1, 2, 3]));
    expect(new Uint8Array(o.user.id as ArrayBuffer)).toEqual(
      new Uint8Array([0, 0, 0, 0, 0, 0, 0, 1]),
    );
    expect(o.user.name).toBe("ana");
    expect(new Uint8Array(o.excludeCredentials?.[0]?.id as ArrayBuffer)).toEqual(
      new Uint8Array([4, 5]),
    );
    expect(o.authenticatorSelection).toEqual({ residentKey: "required" });
  });

  it("decodes request options and keeps the rest", () => {
    const o = parseRequestOptions({
      challenge: "AQID",
      rpId: "localhost",
      userVerification: "preferred",
    });
    expect(new Uint8Array(o.challenge as ArrayBuffer)).toEqual(new Uint8Array([1, 2, 3]));
    expect(o.rpId).toBe("localhost");
    expect(o.allowCredentials).toBeUndefined();
  });
});

describe("credentialToJSON", () => {
  it("prefers toJSON", () => {
    const json = {
      id: "a",
      rawId: "a",
      type: "public-key",
      clientExtensionResults: {},
      response: {},
    };
    const cred: CredentialLike = {
      id: "a",
      rawId: bytes(1),
      type: "public-key",
      response: {},
      getClientExtensionResults: () => ({}),
      toJSON: () => json,
    };
    expect(credentialToJSON(cred)).toBe(json);
  });

  it("serializes a registration by hand", () => {
    const cred: CredentialLike = {
      id: "AQI",
      rawId: bytes(1, 2),
      type: "public-key",
      authenticatorAttachment: "platform",
      response: {
        clientDataJSON: bytes(3),
        attestationObject: bytes(4),
        getTransports: () => ["internal", "hybrid"],
      },
      getClientExtensionResults: () => ({ credProps: { rk: true } }),
    };
    expect(credentialToJSON(cred)).toEqual({
      id: "AQI",
      rawId: "AQI",
      type: "public-key",
      authenticatorAttachment: "platform",
      clientExtensionResults: { credProps: { rk: true } },
      response: {
        clientDataJSON: "Aw",
        attestationObject: "BA",
        transports: ["internal", "hybrid"],
      },
    });
  });

  it("serializes an assertion by hand (null userHandle left out)", () => {
    const cred: CredentialLike = {
      id: "x",
      rawId: bytes(7),
      type: "public-key",
      response: {
        clientDataJSON: bytes(1),
        authenticatorData: bytes(2),
        signature: bytes(3),
        userHandle: null,
      },
      getClientExtensionResults: () => ({}),
    };
    expect(credentialToJSON(cred).response).toEqual({
      clientDataJSON: "AQ",
      authenticatorData: "Ag",
      signature: "Aw",
    });
    expect(credentialToJSON(cred).authenticatorAttachment).toBeNull();
  });
});

describe("isCancelError", () => {
  it.each([
    [new DOMException("x", "NotAllowedError"), true],
    [new DOMException("x", "AbortError"), true],
    [new PasskeyCancelled(), true],
    [new DOMException("x", "InvalidStateError"), false],
    [new Error("x"), false],
    [null, false],
  ])("%s → %s", (e, want) => {
    expect(isCancelError(e)).toBe(want);
  });
});

describe("defaultPasskeyName", () => {
  it.each([
    ["Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0", "Firefox on Linux"],
    [
      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15",
      "Safari on macOS",
    ],
    [
      "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140.0",
      "Edge on Windows",
    ],
    [
      "Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Mobile Safari/537.36",
      "Chrome on Android",
    ],
    [
      "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1",
      "Safari on iOS",
    ],
    ["", "Passkey"],
  ])("%s", (ua, want) => {
    expect(defaultPasskeyName(ua)).toBe(want);
  });
});
