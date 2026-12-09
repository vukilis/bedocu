// "@" in a note: "@username" mentions a user, and the editor's "@"
// autocomplete also inserts links to other notes. Mirrors the server's
// mention syntax (internal/notes/refs.go: mentionRe).
import { relativeNoteLink } from "./links";

/** Characters that may not come right before "@" (word, e-mail, path). */
const BEFORE = String.raw`[^\p{L}\p{N}_.@/\\-]`;
const NAME = String.raw`[\p{L}\p{N}_][\p{L}\p{N}._-]{1,31}`;

/** "@name" with what precedes it (group 1) and the name (group 2). */
const MENTION_RE = new RegExp(`(^|${BEFORE})@(${NAME})`, "gu");

export interface MentionMatch {
  /** Offset of the "@". */
  start: number;
  /** Offset after the name. */
  end: number;
  /** As written (case kept). */
  name: string;
}

/**
 * The mentions of known users in text (known: lower-case usernames). A name
 * ending in '.', '-' or '_' that is not a user counts without them
 * ("@ana." at the end of a sentence).
 */
export function findMentions(text: string, known: ReadonlySet<string>): MentionMatch[] {
  if (!text.includes("@") || known.size === 0) return [];
  const out: MentionMatch[] = [];
  for (const m of text.matchAll(MENTION_RE)) {
    const lead = m[1] ?? "";
    let name = m[2] ?? "";
    if (!known.has(name.toLowerCase())) {
      name = name.replace(/[._-]+$/u, "");
      if (!known.has(name.toLowerCase())) continue;
    }
    const start = (m.index ?? 0) + lead.length;
    out.push({ start, end: start + 1 + name.length, name });
  }
  return out;
}

/**
 * The "@query" the caret is in (text = the line up to the caret), or null.
 * start is the offset of the "@" in text.
 */
export function mentionQueryAt(text: string): { start: number; query: string } | null {
  const m = new RegExp(`(?:^|${BEFORE})@([^\\s@\\[\\]()]{0,64})$`, "u").exec(text);
  if (!m) return null;
  const query = m[1] ?? "";
  return { start: text.length - query.length - 1, query };
}

export interface MentionUser {
  username: string;
  display_name: string;
}

export interface MentionNote {
  title: string;
  /** notes/-relative path of its file ("ideas/api/plan.md"). */
  path: string;
  /** "Category / folder" shown next to the title. */
  where: string;
}

export interface MentionSuggestion {
  kind: "user" | "note";
  label: string;
  detail: string;
  /** What Monaco filters on (starts with "@"). */
  filterText: string;
  insertText: string;
  sortText: string;
}

/** Escapes a note title for use as Markdown link text. */
function linkText(title: string): string {
  return title.replace(/[[\]\\]/g, "\\$&").replace(/\n/g, " ") || "Untitled";
}

/**
 * Autocomplete items for "@": users first ("@name "), then notes
 * ("[Title](relative.md)" from a note in dir).
 */
export function mentionSuggestions(
  users: readonly MentionUser[],
  notes: readonly MentionNote[],
  dir: string,
): MentionSuggestion[] {
  const out: MentionSuggestion[] = users.map((u, i) => ({
    kind: "user",
    label: `@${u.username}`,
    detail: u.display_name && u.display_name !== u.username ? u.display_name : "User",
    filterText: `@${u.username} ${u.display_name}`,
    insertText: `@${u.username} `,
    sortText: `0${String(i).padStart(5, "0")}`,
  }));
  notes.forEach((n, i) => {
    out.push({
      kind: "note",
      label: n.title || "Untitled",
      detail: n.where,
      filterText: `@${n.title}`,
      insertText: `[${linkText(n.title)}](${relativeNoteLink(dir, n.path)})`,
      sortText: `1${String(i).padStart(5, "0")}`,
    });
  });
  return out;
}
