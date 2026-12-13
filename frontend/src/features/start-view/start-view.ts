// What `/` opens (v4.0.0 start view). Rules: AGENTS.md → v4.0.0 decisions.
// Values: "home" | "last" | "search" | "recent" | "project:<id>" | "document:<id>".
import type { StartView } from "@/lib/api/types";
import { loadJSON, saveJSON } from "@/lib/storage";

export type StartTarget =
  | { kind: "home" }
  | { kind: "last" }
  | { kind: "search" }
  | { kind: "recent" }
  | { kind: "project"; id: number }
  | { kind: "document"; id: number };

export type StartKind = StartTarget["kind"];

const SIMPLE = new Set<string>(["home", "last", "search", "recent"]);
const WITH_ID = /^(project|document):([1-9]\d{0,15})$/;

function positiveId(v: unknown): number | undefined {
  const n = typeof v === "string" ? Number(v) : v;
  return typeof n === "number" && Number.isSafeInteger(n) && n > 0 ? n : undefined;
}

/** Parses a start view value; anything unknown or malformed is "home". */
export function parseStartView(v: StartView | null | undefined): StartTarget {
  if (!v) return { kind: "home" };
  if (SIMPLE.has(v)) return { kind: v } as StartTarget;
  const m = WITH_ID.exec(v);
  const id = m ? positiveId(m[2]) : undefined;
  if (!m || id === undefined) return { kind: "home" };
  return m[1] === "project" ? { kind: "project", id } : { kind: "document", id };
}

/** The stored value of a target (inverse of parseStartView). */
export function formatStartView(t: StartTarget): StartView {
  return t.kind === "project" || t.kind === "document" ? `${t.kind}:${t.id}` : t.kind;
}

/** The note `/` should redirect to, if any (`last` needs the remembered note). */
export function redirectDocId(t: StartTarget, lastNote: number | undefined): number | undefined {
  if (t.kind === "document") return t.id;
  if (t.kind === "last") return lastNote;
  return undefined;
}

/**
 * Which recent changes the home page lists: 0 = every project, a project id,
 * or undefined = none (the plain welcome page).
 */
export function recentProjectId(t: StartTarget): number | undefined {
  if (t.kind === "recent") return 0;
  if (t.kind === "project") return t.id;
  return undefined;
}

/** localStorage key (with the bedocu: prefix): the last note opened in this browser. */
export const LAST_NOTE_KEY = "last-note";

export function parseLastNote(v: unknown): number | undefined {
  return positiveId(v);
}

export function loadLastNote(): number | undefined {
  return parseLastNote(loadJSON(LAST_NOTE_KEY));
}

export function rememberLastNote(id: number): void {
  saveJSON(LAST_NOTE_KEY, id);
}

/**
 * The start view applies only when `/` is the first app page of a page load
 * (a fresh visit or the landing after login); clicking Home later just shows
 * home. The first app page of any other path takes it too. Returns true once.
 */
let consumed = false;
export function takeFirstLanding(): boolean {
  if (consumed) return false;
  consumed = true;
  return true;
}

/** Tests only. */
export function resetFirstLanding(): void {
  consumed = false;
}
