// Template placeholders: {{title}}, {{date}}, {{time}}, {{author}},
// {{project}} (spaces inside the braces are allowed: "{{ date }}"). They
// are filled on the client when a note is created from a template; the
// server stores template bodies verbatim.

export const PLACEHOLDERS = ["title", "date", "time", "author", "project"] as const;
export type Placeholder = (typeof PLACEHOLDERS)[number];

export type PlaceholderValues = Partial<Record<Placeholder, string>>;

const PLACEHOLDER_RE = /\{\{\s*(title|date|time|author|project)\s*\}\}/g;

/**
 * Replaces the placeholders that values has a value for; the others (and
 * unknown "{{names}}") stay as written, so a later pass can fill them.
 */
export function fillPlaceholders(content: string, values: PlaceholderValues): string {
  if (!content.includes("{{")) return content;
  return content.replace(PLACEHOLDER_RE, (whole, name: Placeholder) => values[name] ?? whole);
}

/** Whether content still has one of the given placeholders. */
export function hasPlaceholder(content: string, names: readonly Placeholder[]): boolean {
  for (const m of content.matchAll(PLACEHOLDER_RE)) {
    if (names.includes(m[1] as Placeholder)) return true;
  }
  return false;
}

/**
 * {{title}} and {{project}} of a note made from a template: the title
 * (trimmed, "Untitled" when empty) and the project's name (left as written
 * while unknown).
 */
export function notePlaceholders(title: string, project: string | undefined): PlaceholderValues {
  return { title: title.trim() || "Untitled", project };
}
