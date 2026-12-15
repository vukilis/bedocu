import type { AuthMethodId } from "./api/types";

/** How each sign-in method reads in "Signed in with …" (sessions lists). */
export const AUTH_METHOD_LABELS: Record<AuthMethodId, string> = {
  password: "password",
  email_code: "email code",
  magic_link: "email link",
  passkey: "passkey",
  google: "Google",
};

/** "password", "SSO" for a GUI provider (sso:<id>), or the raw id for an unknown method. */
export function authMethodLabel(m: string): string {
  if (/^sso:\d+$/.test(m)) return "SSO";
  return AUTH_METHOD_LABELS[m as AuthMethodId] ?? m;
}
