import { isApiError } from "./client";

/** A user-facing message for an API error (toasts, inline form errors). */
export function apiErrorMessage(error: unknown, fallback = "Something went wrong."): string {
  if (!isApiError(error)) return fallback;
  switch (error.code) {
    case "project_name_taken":
      return "You already have a project with this name.";
    case "project_not_empty":
      return "The project still has documents (including archived ones). Move or delete them first.";
    case "folder_taken":
      return "A folder with this name already exists here.";
    case "collection_name_taken":
      return "This project already has a collection with this name.";
    case "collection_not_empty":
      return "The collection still has documents (including archived ones). Move or delete them first.";
    case "invalid_location":
      return "A folder must be inside a collection. Choose a collection first.";
    case "version_conflict":
      return "Someone else saved this document in the meantime.";
    case "email_taken":
      return "Another account already uses this email.";
    case "invalid_code":
      return "The code is wrong or has expired.";
    case "mail_unavailable":
      return "This server can't send mail. Ask an administrator to set up SMTP.";
    case "email_missing":
      return "Add an email to your profile first.";
    case "email_verified":
      return "Your email is already verified.";
    case "username_taken":
      return "This username is already taken.";
    case "signup_disabled":
      return "Sign-up is not enabled on this server.";
    case "last_sign_in_method":
      return "This is your only way to sign in. Set a password, add a passkey or link another account first.";
    case "invalid_passkey":
      return "The passkey could not be verified, or the request expired. Please try again.";
    case "passkey_taken":
      return "This passkey is already registered.";
    case "provider_name_taken":
      return "Another provider already has this name.";
    case "secret_key_missing":
      return "BEDOCU_SECRET_KEY is not set, so provider secrets can't be stored.";
    case "totp_enabled":
      return "Two-factor authentication is already on.";
    case "totp_not_set_up":
      return "The setup expired. Start it again.";
    case "invalid_provider":
      return error.message || fallback;
    case "content_blocked":
      return error.message || "The note contains text that is not allowed here.";
    case "signup_blocked":
      return "Sign-up is not allowed for this account.";
    case "invalid_pattern":
      return error.message || "The pattern is not valid.";
    case "role_name_taken":
      return "A role with this name already exists.";
    case "builtin_role":
      return "Built-in roles (admin, user) can't be changed.";
    case "last_admin":
      return "At least one active admin must remain. Make another user an admin first.";
    case "wrong_password":
      return "Wrong password.";
    case "template_name_taken":
      return "A template with this name already exists here.";
    case "emoji_name_taken":
      return "An emoji with this name already exists.";
    case "invalid_name":
      return "Use 1–32 lowercase letters, digits, _ + or -.";
    case "group_name_taken":
      return "A group with this name already exists.";
    case "subject_not_bound":
      return "Give this user or group access to the project first; an override only refines a project entry.";
    case "role_not_bound":
      return "Bind the role to the project first; an override only refines a project binding.";
    case "invalid_icon":
      return "This icon can't be used.";
    case "invalid_color":
      return "This color can't be used.";
    case "share_exists":
      return "This note already has a public link.";
    case "webhook_limit":
      return "You have the most webhooks allowed. Delete one first.";
    case "webhook_disabled":
      return "The webhook is switched off. Switch it on first.";
    case "too_many_requests":
      return "Too many attempts. Wait a few minutes and try again.";
    case "too_large":
    case "unsupported_type":
      return error.message || fallback;
    case "not_found":
      return "Not found, or you don't have access.";
    case "network_error":
      return "Cannot reach the server. Check your connection.";
    case "bad_request":
      return error.message || fallback;
    default:
      return fallback;
  }
}
