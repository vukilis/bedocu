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
    case "template_name_taken":
      return "A template with this name already exists here.";
    case "emoji_name_taken":
      return "An emoji with this name already exists.";
    case "invalid_name":
      return "Use 1–32 lowercase letters, digits, _ + or -.";
    case "role_not_bound":
      return "Bind the role to the project first; an override only refines a project binding.";
    case "invalid_icon":
      return "This icon can't be used.";
    case "invalid_color":
      return "This color can't be used.";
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
