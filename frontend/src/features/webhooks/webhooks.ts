import type { UpdateWebhookRequest, Webhook, WebhookDelivery } from "@/lib/api/types";
import { formatRelative } from "@/lib/datetime";

// Helpers of the webhook list, form and delivery log (no React: tested on
// their own). Event types are the server's (events.Types in Go).

const AREAS: { prefix: string; label: string; hint?: string }[] = [
  { prefix: "document", label: "Notes" },
  { prefix: "collection", label: "Collections" },
  { prefix: "folder", label: "Folders" },
  { prefix: "project", label: "Projects" },
  { prefix: "access", label: "Access" },
  { prefix: "template", label: "Templates" },
  { prefix: "tag", label: "Tags" },
  { prefix: "share", label: "Public links" },
  { prefix: "notification", label: "Your notifications" },
];

const EVENTS: Record<string, string> = {
  "document.created": "Note created",
  "document.updated": "Note edited",
  "document.moved": "Note moved",
  "document.archived": "Note archived",
  "document.restored": "Note restored from the archive",
  "document.deleted": "Note deleted for good",
  "collection.created": "Collection created",
  "collection.updated": "Collection renamed or changed",
  "collection.moved": "Collection moved to another project",
  "collection.deleted": "Collection deleted",
  "folder.renamed": "Folder renamed",
  "folder.moved": "Folder moved",
  "project.created": "Project created",
  "project.updated": "Project renamed or changed",
  "project.deleted": "Project deleted",
  "access.changed": "Someone's access changed",
  "template.created": "Template created",
  "template.updated": "Template edited",
  "template.deleted": "Template deleted",
  "tag.renamed": "Tag renamed",
  "tag.removed": "Tag removed",
  "share.created": "Public link created",
  "share.updated": "Public link changed",
  "share.revoked": "Public link revoked",
  "share.expired": "Public link expired",
  "notification.created": "New notification",
  "notification.read": "Notification read",
  "notification.deleted": "Notification dismissed",
  "notification.seen": "Notification panel opened",
  ping: "Test",
};

/** "Note created" for "document.created"; unknown types show as they are. */
export function eventLabel(type: string): string {
  return EVENTS[type] ?? type;
}

export interface EventGroup {
  label: string;
  types: string[];
}

/** The offered event types by area, in the server's order; unknown areas come last. */
export function eventGroups(types: string[]): EventGroup[] {
  const area = (t: string) => t.slice(0, t.indexOf("."));
  const known = AREAS.map(({ prefix, label }) => ({
    label,
    types: types.filter((t) => area(t) === prefix),
  }));
  const other = types.filter((t) => !AREAS.some((a) => a.prefix === area(t)));
  return [...known, { label: "Other", types: other }].filter((g) => g.types.length > 0);
}

/** A group's checkbox: all, some or none of its types picked. */
export function groupState(
  types: string[],
  picked: ReadonlySet<string>,
): boolean | "indeterminate" {
  const n = types.filter((t) => picked.has(t)).length;
  return n === types.length ? true : n > 0 ? "indeterminate" : false;
}

/** `picked` with `types` added or removed. */
export function togglePicked(
  picked: ReadonlySet<string>,
  types: string[],
  on: boolean,
): Set<string> {
  const next = new Set(picked);
  for (const t of types) {
    if (on) next.add(t);
    else next.delete(t);
  }
  return next;
}

/** "All events", "Note created, Note edited" or "Note created and 4 more". */
export function eventSummary(types: string[], offered: string[]): string {
  if (types.length > 0 && types.length === offered.length) return "All events";
  const [first = "", second] = types.map(eventLabel);
  if (types.length <= 2) return second ? `${first}, ${second}` : first;
  return `${first} and ${types.length - 1} more`;
}

export interface WebhookState {
  label: string;
  tone: "ok" | "off" | "warning" | "error";
  /** What is wrong and what to do about it. */
  detail?: string;
}

/** What the list says about a webhook. */
export function webhookState(w: Webhook, admin: boolean): WebhookState {
  if (!w.enabled) {
    if (w.disabled_reason === "gone")
      return {
        label: "Switched off",
        tone: "error",
        detail:
          "bedocu switched it off: the receiver answered 410 Gone, so it no longer wants these events.",
      };
    if (w.disabled_reason === "failures")
      return {
        label: "Switched off",
        tone: "error",
        detail:
          "bedocu switched it off: too many deliveries in a row failed. Fix the receiver, send a test, then switch it on again.",
      };
    return { label: "Off", tone: "off" };
  }
  if (w.problem === "secret")
    return {
      label: "Not sending",
      tone: "error",
      detail: admin
        ? "Its signing secret can't be read: BEDOCU_SECRET_KEY changed or is missing. Put the old key back, or create a new secret."
        : "Its signing secret can't be read. Create a new secret, or ask an admin.",
    };
  if (w.problem === "project")
    return {
      label: "Not sending",
      tone: "error",
      detail:
        "The project it is limited to was deleted, or you no longer have access to it. Edit it to pick another one.",
    };
  if (w.failure_count > 0 || w.retrying > 0) {
    const failed =
      w.failure_count > 0
        ? `${w.failure_count} ${w.failure_count === 1 ? "delivery" : "deliveries"} in a row failed for good.`
        : "";
    const waiting =
      w.retrying > 0
        ? `${w.retrying} ${w.retrying === 1 ? "delivery is" : "deliveries are"} waiting for another try.`
        : "";
    return {
      label: "Failing",
      tone: "warning",
      detail: [failed, waiting].filter(Boolean).join(" "),
    };
  }
  return { label: "On", tone: "ok" };
}

export interface WebhookForm {
  name: string;
  url: string;
  types: ReadonlySet<string>;
  /** A Select value: "all", a project id, or "gone" (its project no longer exists). */
  project: string;
}

export function formOf(w: Webhook | null): WebhookForm {
  return {
    name: w?.name ?? "",
    url: w?.url ?? "",
    types: new Set(w?.event_types ?? []),
    project: !w?.project_limited ? "all" : w.project_id === null ? "gone" : String(w.project_id),
  };
}

/** null = every project. */
export function projectIdOf(value: string): number | null {
  const id = Number(value);
  return Number.isInteger(id) && id > 0 ? id : null;
}

/** Only what the form changed, so saving never resends a hidden project. */
export function patchOf(w: Webhook, form: WebhookForm, offered: string[]): UpdateWebhookRequest {
  const before = formOf(w);
  const patch: UpdateWebhookRequest = {};
  if (form.name.trim() !== before.name) patch.name = form.name.trim();
  if (form.url.trim() !== before.url) patch.url = form.url.trim();
  if (form.types.size !== before.types.size || [...form.types].some((t) => !before.types.has(t)))
    patch.event_types = offered.filter((t) => form.types.has(t));
  if (form.project !== before.project) patch.project_id = projectIdOf(form.project);
  return patch;
}

/** A hint under the URL field before the server refuses it; "" = fine so far. */
export function urlProblem(url: string, allowPrivate: boolean): string {
  const v = url.trim();
  if (v === "") return "";
  if (/^http:\/\//i.test(v) && !allowPrivate) return "The address must start with https://.";
  if (!URL.canParse(v) || !/^https?:\/\//i.test(v))
    return `Enter a full address, e.g. https://example.com/hook.`;
  return "";
}

/** "Waiting", "Delivered" or "Failed", with a tone for the badge. */
export function deliveryState(d: Pick<WebhookDelivery, "status" | "attempts">): WebhookState {
  if (d.status === "ok") return { label: "Delivered", tone: "ok" };
  if (d.status === "failed") return { label: "Failed", tone: "error" };
  return d.attempts > 0
    ? { label: "Will retry", tone: "warning" }
    : { label: "Waiting", tone: "off" };
}

/** "HTTP 500: receiver answered with an error", "connection refused" or "HTTP 204". */
export function deliveryResult(d: Pick<WebhookDelivery, "status_code" | "error">): string {
  const code = d.status_code === null ? "" : `HTTP ${d.status_code}`;
  return [code, d.error].filter(Boolean).join(": ");
}

/** "next try in 8 minutes"; retries that are due wait for their turn. */
export function nextAttempt(at: number, now = Date.now()): string {
  if (at <= now) return "next try now";
  return at - now < 60_000 ? "next try within a minute" : `next try ${formatRelative(at, now)}`;
}
