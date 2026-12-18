// The login page's QR sign-in as a small state machine (decided 2026-12-17):
// start → show the code → poll every QR_POLL_MS until a device approves,
// denies or the code expires. Pure, so the transitions are unit-tested.
import type { QrPoll, QrStart, User } from "@/lib/api/types";

/** How often the waiting browser asks whether the code was approved. */
export const QR_POLL_MS = 2000;

export type QrState =
  | { phase: "starting" }
  | { phase: "waiting"; code: QrStart; scanned: boolean }
  | { phase: "approved"; user: User }
  | { phase: "denied" }
  | { phase: "expired" }
  | { phase: "error"; error: unknown };

export type QrEvent =
  /** A new code is being requested (first show, Try again, Refresh). */
  | { type: "restart" }
  | { type: "started"; code: QrStart }
  /** An answer of POST /auth/qr/poll, at `now` (unix ms). */
  | { type: "polled"; res: QrPoll; now: number }
  /** The clock moved on (a code past expires_at is expired without asking). */
  | { type: "tick"; now: number }
  | { type: "failed"; error: unknown };

export const initialQrState: QrState = { phase: "starting" };

export function qrReducer(state: QrState, event: QrEvent): QrState {
  switch (event.type) {
    case "restart":
      return { phase: "starting" };
    case "started":
      return { phase: "waiting", code: event.code, scanned: false };
    case "failed":
      return { phase: "error", error: event.error };
    case "tick":
      if (state.phase === "waiting" && event.now >= state.code.expires_at) {
        return { phase: "expired" };
      }
      return state;
    case "polled": {
      // A late answer for a code that is no longer shown changes nothing.
      if (state.phase !== "waiting") return state;
      const { status, user } = event.res;
      switch (status) {
        case "approved":
          return user ? { phase: "approved", user } : { phase: "error", error: null };
        case "denied":
          return { phase: "denied" };
        case "expired":
          return { phase: "expired" };
        case "scanned":
        case "pending": {
          if (event.now >= state.code.expires_at) return { phase: "expired" };
          const scanned = status === "scanned" || state.scanned;
          return scanned === state.scanned ? state : { ...state, scanned };
        }
        default:
          return state;
      }
    }
  }
}

/** Whether the state still needs polling. */
export function isPolling(state: QrState): boolean {
  return state.phase === "waiting";
}

/** The approving device's answer to a QR sign-in request. */
export type QrAnswer = "approve" | "deny";

const answerKey = (id: string) => `bedocu:qr-answer:${id}`;

/**
 * The answer this tab already sent for request id, or null. Kept in
 * sessionStorage because a phone browser often reloads a tab it put in the
 * background: the request is used by then (404), and the page must still
 * say "approved" instead of "expired".
 */
export function readQrAnswer(
  id: string,
  storage: Pick<Storage, "getItem"> | undefined = safeSession(),
): QrAnswer | null {
  try {
    const v = storage?.getItem(answerKey(id));
    return v === "approve" || v === "deny" ? v : null;
  } catch {
    return null;
  }
}

/** Remembers the answer sent for request id (see readQrAnswer). */
export function writeQrAnswer(
  id: string,
  answer: QrAnswer,
  storage: Pick<Storage, "setItem"> | undefined = safeSession(),
): void {
  try {
    storage?.setItem(answerKey(id), answer);
  } catch {
    // Storage full or blocked: the page just can't survive a reload.
  }
}

function safeSession(): Storage | undefined {
  try {
    return typeof sessionStorage === "undefined" ? undefined : sessionStorage;
  } catch {
    return undefined;
  }
}
