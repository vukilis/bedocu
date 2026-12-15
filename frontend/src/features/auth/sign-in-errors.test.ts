import { describe, expect, it } from "vitest";
import { ApiError } from "@/lib/api/client";
import type { ErrorCode } from "@/lib/api/types";
import { externalSignInMessage, signInErrorMessage } from "./sign-in-errors";

describe("signInErrorMessage", () => {
  const err = (status: number, code: ErrorCode) => new ApiError(status, code, code);

  it.each([
    ["password", 401, "invalid_credentials", "Invalid username or password."],
    ["code", 401, "invalid_code", "The code is wrong or has expired."],
    ["link", 401, "invalid_code", "This link is invalid, used or expired."],
    ["request", 429, "too_many_requests", "Too many emails requested."],
    ["code", 429, "too_many_requests", "Too many attempts."],
    ["password", 403, "method_disabled", "Password sign-in is turned off."],
    ["request", 403, "method_disabled", "This sign-in method is turned off."],
    ["code", 403, "account_disabled", "This account is disabled."],
    ["passkey", 401, "invalid_credentials", "This passkey could not be verified"],
    ["passkey", 401, "invalid_passkey", "This passkey could not be verified"],
    ["passkey", 403, "method_disabled", "Passkey sign-in is turned off."],
    ["passkey", 429, "too_many_requests", "Too many attempts."],
  ] as const)("%s %s %s", (step, status, code, want) => {
    expect(signInErrorMessage(err(status, code), step)).toContain(want);
  });

  it("falls back per step", () => {
    expect(signInErrorMessage(new Error("x"), "request")).toBe(
      "Could not send the email. Please try again.",
    );
    expect(signInErrorMessage(err(500, "internal"))).toBe("Could not sign in. Please try again.");
  });
});

describe("externalSignInMessage", () => {
  it.each([
    ["google_unavailable", "not available"],
    ["state_mismatch", "try again"],
    ["email_unverified", "not verified"],
    ["no_account", "no account"],
    ["domain_not_allowed", "domain"],
    ["account_disabled", "disabled"],
    ["identity_taken", "already linked"],
  ])("%s", (code, want) => {
    expect(externalSignInMessage(code)).toContain(want);
  });

  it("names the provider", () => {
    expect(externalSignInMessage("sso_unavailable", "GitLab")).toBe(
      "Sign-in with GitLab is not available right now. Please try again later.",
    );
    expect(externalSignInMessage("identity_taken", "Acme SSO")).toContain(
      "This Acme SSO account is already linked",
    );
    expect(externalSignInMessage(undefined, "GitHub")).toBe(
      "Could not sign in with GitHub. Please try again.",
    );
  });

  it("falls back for unknown or missing codes", () => {
    const fallback = "Could not sign in with Google. Please try again.";
    expect(externalSignInMessage("weird")).toBe(fallback);
    expect(externalSignInMessage(undefined)).toBe(fallback);
  });
});
