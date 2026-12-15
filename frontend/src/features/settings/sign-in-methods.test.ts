import { describe, expect, it } from "vitest";
import {
  GOOGLE_LINK_URL,
  identityLabel,
  linkableProviders,
  methodState,
  providerLabel,
  ssoLinkUrl,
} from "./sign-in-methods";

const none = { email: "", email_verified: false, has_password: true };
const unverified = { email: "a@example.com", email_verified: false, has_password: true };
const verified = { email: "a@example.com", email_verified: true, has_password: true };

describe("methodState", () => {
  it("password is set and links to the Password card", () => {
    expect(methodState("password", none)).toEqual({
      label: "Password",
      state: "Set",
      tone: "ready",
      action: { label: "Change", target: "password" },
    });
  });

  it("offers to set a password when the account has none", () => {
    expect(methodState("password", { ...verified, has_password: false })).toEqual({
      label: "Password",
      state: "Not set",
      tone: "action",
      action: { label: "Set password", target: "password" },
    });
  });

  it.each(["email_code", "magic_link"])("%s depends on the email", (id) => {
    expect(methodState(id, verified).tone).toBe("ready");
    expect(methodState(id, verified).state).toContain("a@example.com");
    expect(methodState(id, verified).action).toBeUndefined();
    expect(methodState(id, unverified).action).toEqual({ label: "Verify", target: "email" });
    expect(methodState(id, none).action).toEqual({ label: "Add an email", target: "email" });
  });

  it("labels the email methods", () => {
    expect(methodState("email_code", verified).label).toBe("Email code");
    expect(methodState("email_code", verified).state).toBe("Ready · codes go to a@example.com");
    expect(methodState("magic_link", verified).state).toBe("Ready · links go to a@example.com");
  });

  it("google is linked or offers a link", () => {
    expect(methodState("google", verified, [{ provider: "google", email: "a@gmail.com" }])).toEqual(
      { label: "Google", state: "Linked · a@gmail.com", tone: "ready" },
    );
    expect(methodState("google", verified, [{ provider: "sso:3", email: "x" }])).toEqual({
      label: "Google",
      state: "Not linked",
      tone: "action",
      action: { label: "Link Google", href: GOOGLE_LINK_URL },
    });
  });

  it("sso providers are linked or offer a link", () => {
    expect(
      methodState("sso:4", verified, [{ provider: "sso:4", email: "a@x.io" }], "Acme"),
    ).toEqual({ label: "Acme", state: "Linked · a@x.io", tone: "ready" });
    expect(methodState("sso:4", verified, [{ provider: "sso:5", email: "" }], "Acme")).toEqual({
      label: "Acme",
      state: "Not linked",
      tone: "action",
      action: { label: "Link Acme", href: ssoLinkUrl(4) },
    });
  });

  it("passkey shows the account's passkeys", () => {
    expect(methodState("passkey", { ...none, passkeys: 0 })).toEqual({
      label: "Passkey",
      state: "No passkey yet",
      tone: "action",
      action: { label: "Add a passkey", target: "passkeys" },
    });
    expect(methodState("passkey", { ...none, passkeys: 1 })).toMatchObject({
      state: "1 passkey",
      tone: "ready",
      action: { label: "Manage", target: "passkeys" },
    });
    expect(methodState("passkey", { ...none, passkeys: 3 }).state).toBe("3 passkeys");
    expect(methodState("passkey", none).action).toBeUndefined();
  });

  it.each(["unknown", "sso:x"])("%s is not available yet", (id) => {
    const s = methodState(id, verified);
    expect(s.tone).toBe("unavailable");
    expect(s.action).toBeUndefined();
  });
});

describe("GOOGLE_LINK_URL", () => {
  it("links and comes back to the Security tab", () => {
    expect(GOOGLE_LINK_URL).toBe(
      "/api/v1/auth/google/start?redirect=%2Fsettings%3Ftab%3Dsecurity&link=1",
    );
  });
});

describe("providerLabel", () => {
  it.each([
    ["google", "Google"],
    ["sso:3", "SSO"],
  ])("%s", (p, want) => {
    expect(providerLabel(p)).toBe(want);
  });
});

describe("ssoLinkUrl", () => {
  it("links and comes back to the Security tab", () => {
    expect(ssoLinkUrl(7)).toBe(
      "/api/v1/auth/sso/7/start?redirect=%2Fsettings%3Ftab%3Dsecurity&link=1",
    );
  });
});

describe("linkableProviders", () => {
  const methods = [
    { id: "password", label: "Password" },
    { id: "google", label: "Google" },
    { id: "sso:1", label: "GitLab", template: "gitlab" },
    { id: "sso:2", label: "Acme" },
  ];

  it("lists the external methods not linked yet", () => {
    expect(linkableProviders(methods, [{ provider: "sso:1", email: "" }])).toEqual([
      { id: "google", label: "Google", template: "google", href: GOOGLE_LINK_URL },
      { id: "sso:2", label: "Acme", template: "custom", href: ssoLinkUrl(2) },
    ]);
  });

  it("is empty when everything is linked", () => {
    const all = ["google", "sso:1", "sso:2"].map((provider) => ({ provider, email: "" }));
    expect(linkableProviders(methods, all)).toEqual([]);
  });
});

describe("identityLabel", () => {
  it("prefers the server's label", () => {
    expect(identityLabel({ provider: "sso:3", label: "Acme" })).toBe("Acme");
    expect(identityLabel({ provider: "google", label: "" })).toBe("Google");
  });
});
