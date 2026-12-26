import type { Notification } from "@/lib/api/types";

/** The verb between the actor and the note title ("alice edited Plan"). */
export function notificationVerb(kind: Notification["kind"]): string {
  switch (kind) {
    case "change":
      return "edited";
    case "flagged":
      return "saved flagged content in";
    case "webhook_disabled":
      return "switched off the webhook";
    default:
      return "mentioned you in";
  }
}

/** Who and what it is about: a note, or the webhook bedocu switched off. */
export function notificationParts(n: Pick<Notification, "actor" | "document" | "webhook">): {
  who: string;
  title: string;
} {
  if (n.webhook) return { who: "bedocu", title: n.webhook.name };
  return {
    who: n.actor?.username ?? "A deleted user",
    title: n.document?.title || "Untitled",
  };
}
