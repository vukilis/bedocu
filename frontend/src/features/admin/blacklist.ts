import type {
  BlacklistAction,
  BlacklistExport,
  BlacklistKind,
  BlacklistRule,
} from "@/lib/api/types";

/** Kinds in display order (sign-up rules first, then content). */
export const BLACKLIST_KINDS: readonly BlacklistKind[] = ["email", "username", "ip", "content"];

export interface KindInfo {
  label: string;
  /** How a plain (non-regex) pattern matches. */
  help: string;
  placeholder: string;
}

export const KIND_INFO: Record<BlacklistKind, KindInfo> = {
  email: {
    label: "Email / domain",
    help: "Blocks sign-up. An address matches exactly; a domain (no @, or starting with @) also matches its subdomains.",
    placeholder: "example.com",
  },
  username: {
    label: "Username",
    help: "Blocks sign-up with this exact username (case-insensitive).",
    placeholder: "admin",
  },
  ip: {
    label: "IP address",
    help: "Blocks sign-up from an address or a CIDR range.",
    placeholder: "203.0.113.0/24",
  },
  content: {
    label: "Content",
    help: "Checked on every save, import and new note (title and text, admins included). Plain text matches anywhere, case-insensitive.",
    placeholder: "confidential",
  },
};

export const ACTION_LABELS: Record<BlacklistAction, string> = {
  block: "Block",
  reject: "Reject",
  flag: "Flag",
};

/** The only action of sign-up kinds; content rules default to reject. */
export function defaultAction(kind: BlacklistKind): BlacklistAction {
  return kind === "content" ? "reject" : "block";
}

/** The rules of each kind, in BLACKLIST_KINDS order, sorted by pattern. */
export function groupRules(rules: readonly BlacklistRule[]): [BlacklistKind, BlacklistRule[]][] {
  return BLACKLIST_KINDS.map((k) => [
    k,
    rules
      .filter((r) => r.kind === k)
      .sort((a, b) => a.pattern.localeCompare(b.pattern) || a.id - b.id),
  ]);
}

/**
 * A client-side check before saving: "" when the pattern looks fine. The
 * server validates regexes (Go RE2), so only obvious mistakes are caught here.
 */
export function patternProblem(kind: BlacklistKind, pattern: string, isRegex: boolean): string {
  const p = pattern.trim();
  if (p === "") return "Enter a pattern.";
  if (isRegex) return "";
  if (kind === "email" && /\s/.test(p)) return "An address or domain has no spaces.";
  if (kind === "username" && /\s/.test(p)) return "A username has no spaces.";
  if (kind === "ip" && !/^[0-9a-fA-F:.]+(\/\d{1,3})?$/.test(p)) {
    return "Use an IP address or a CIDR range (e.g. 203.0.113.0/24).";
  }
  return "";
}

/**
 * Reads an export file for import: the export object, or a message when the
 * file is not one. Rule fields are checked by the server; only the shape is
 * checked here.
 */
export function parseBlacklistExport(text: string): BlacklistExport | string {
  let v: unknown;
  try {
    v = JSON.parse(text);
  } catch {
    return "The file is not JSON.";
  }
  if (typeof v !== "object" || v === null || !("rules" in v) || !Array.isArray(v.rules)) {
    return "The file is not a blacklist export (no rules list).";
  }
  if (!("version" in v) || v.version !== 1) return "Unsupported export version.";
  const rules: BlacklistExport["rules"] = [];
  for (const r of v.rules as unknown[]) {
    if (typeof r !== "object" || r === null) return "A rule in the file is not an object.";
    const o = r as Record<string, unknown>;
    rules.push({
      kind: String(o.kind ?? "") as BlacklistKind,
      pattern: String(o.pattern ?? ""),
      is_regex: o.is_regex === true,
      action: String(o.action ?? "") as BlacklistAction,
      note: typeof o.note === "string" ? o.note : "",
    });
  }
  return { version: 1, rules };
}

/** "3 hits", "1 hit", "No hits". */
export function hitLabel(n: number): string {
  if (n === 0) return "No hits";
  return n === 1 ? "1 hit" : `${n} hits`;
}
