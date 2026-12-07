import { isApiError } from "./client";

/** A user-facing message for an API error (toasts, inline form errors). */
export function apiErrorMessage(error: unknown, fallback = "Something went wrong."): string {
  if (!isApiError(error)) return fallback;
  switch (error.code) {
    case "category_name_taken":
      return "You already have a category with this name.";
    case "category_not_empty":
      return "The category still has documents (including archived ones). Move or delete them first.";
    case "folder_taken":
      return "A folder with this name already exists here.";
    case "version_conflict":
      return "Someone else saved this document in the meantime.";
    case "username_taken":
      return "This username is already taken.";
    case "role_name_taken":
      return "A role with this name already exists.";
    case "builtin_role":
      return "Built-in roles (admin, user) can't be changed.";
    case "last_admin":
      return "At least one active admin must remain. Make another user an admin first.";
    case "wrong_password":
      return "Wrong password.";
    case "share_exists":
      return "This note already has a public link.";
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
