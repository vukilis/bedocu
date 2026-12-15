import { isApiError } from "@/lib/api/client";

/** What the failed request was doing, for the wording of its error. */
export type SignInStep = "password" | "request" | "code" | "link" | "passkey";

const FALLBACK: Record<SignInStep, string> = {
  password: "Could not sign in. Please try again.",
  request: "Could not send the email. Please try again.",
  code: "Could not sign in. Please try again.",
  link: "Could not sign in with this link. Please try again.",
  passkey: "Could not sign in with a passkey. Please try again.",
};

/** A friendly message for a failed sign-in request on the login pages. */
export function signInErrorMessage(error: unknown, step: SignInStep = "password"): string {
  if (!isApiError(error)) return FALLBACK[step];
  switch (error.code) {
    case "invalid_passkey":
    case "invalid_credentials":
      return step === "passkey"
        ? "This passkey could not be verified or is not registered here."
        : "Invalid username or password.";
    case "invalid_code":
      return step === "link"
        ? "This link is invalid, used or expired."
        : "The code is wrong or has expired.";
    case "too_many_requests":
      return step === "request"
        ? "Too many emails requested. Please wait a few minutes and try again."
        : "Too many attempts. Please wait a few minutes and try again.";
    case "account_disabled":
      return "This account is disabled. Contact an administrator.";
    case "method_disabled":
      return step === "password"
        ? "Password sign-in is turned off."
        : step === "passkey"
          ? "Passkey sign-in is turned off."
          : "This sign-in method is turned off.";
    case "network_error":
      return "Cannot reach the server. Check your connection.";
    default:
      return FALLBACK[step];
  }
}

/**
 * A friendly message for the `error` code an external sign-in (Google or an
 * SSO provider) ends with (/login/done, /login?error=). `provider` names it
 * in the sentence. Unknown codes get a generic sentence.
 */
export function externalSignInMessage(code: string | undefined, provider = "Google"): string {
  switch (code) {
    case "google_unavailable":
      return "Sign-in with Google is not available right now. Please try again later.";
    case "sso_unavailable":
      return `Sign-in with ${provider} is not available right now. Please try again later.`;
    case "state_mismatch":
      return "The sign-in took too long or was started in another tab. Please try again.";
    case "email_unverified":
      return `${provider} has not verified this email address, so it can't be used here.`;
    case "no_account":
      return `There is no account for this ${provider} address. Ask an administrator to create one.`;
    case "domain_not_allowed":
      return "Accounts with this email domain can't sign in here.";
    case "account_disabled":
      return "This account is disabled. Contact an administrator.";
    case "identity_taken":
      return `This ${provider} account is already linked to another bedocu account.`;
    case "cancelled":
      return `${provider} sign-in was cancelled.`;
    case "not_signed_in":
      return `Your session ended before the ${provider} account could be linked. Sign in and try again.`;
    default:
      return `Could not sign in with ${provider}. Please try again.`;
  }
}

/** "Continue with email" answered none: no enabled method takes this address. */
export const EMAIL_NOT_USABLE = "This email address can't be used to sign in here.";
