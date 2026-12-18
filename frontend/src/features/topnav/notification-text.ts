import type { Notification } from "@/lib/api/types";

/** The verb between the actor and the note title ("alice edited Plan"). */
export function notificationVerb(kind: Notification["kind"]): string {
  switch (kind) {
    case "change":
      return "edited";
    case "flagged":
      return "saved flagged content in";
    default:
      return "mentioned you in";
  }
}
