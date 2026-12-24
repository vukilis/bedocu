// How notes are shown: the reading and editor preferences (v8.5.0).
import type { NoteFont, NoteWidth, Preferences } from "@/lib/api/types";

/** Choices of the note_width preference (Go: config.NoteWidths). */
export const NOTE_WIDTH_OPTIONS: readonly { value: NoteWidth; label: string }[] = [
  { value: "normal", label: "Normal" },
  { value: "wide", label: "Wide" },
  { value: "full", label: "Full" },
];

/** The note_width preference, "normal" when unset or unknown. */
export function noteWidth(v: unknown): NoteWidth {
  return NOTE_WIDTH_OPTIONS.find((o) => o.value === v)?.value ?? "normal";
}

/** Max width of the rendered note. */
export const NOTE_WIDTH_CLASS: Record<NoteWidth, string> = {
  normal: "max-w-3xl",
  wide: "max-w-5xl",
  full: "max-w-none",
};

/** Choices of the note_font preference (Go: config.NoteFonts); system fonts only. */
export const NOTE_FONT_OPTIONS: readonly { value: NoteFont; label: string }[] = [
  { value: "sans", label: "Sans" },
  { value: "serif", label: "Serif" },
  { value: "mono", label: "Mono" },
];

/** The note_font preference, "sans" when unset or unknown. */
export function noteFont(v: unknown): NoteFont {
  return NOTE_FONT_OPTIONS.find((o) => o.value === v)?.value ?? "sans";
}

/** Font of the rendered note (code keeps its own monospace font). */
export const NOTE_FONT_CLASS: Record<NoteFont, string> = {
  sans: "font-sans",
  serif: "font-serif",
  mono: "font-mono",
};

/** px of the Markdown source: editor_text_size, where 0 means "the same as the note text". */
export function editorTextSize(
  prefs: Pick<Preferences, "editor_text_size" | "note_text_size"> | undefined,
): number {
  return prefs?.editor_text_size || prefs?.note_text_size || 16;
}
