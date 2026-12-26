// Settings → Preferences → Reading & editor: how notes look when read and written.
import { useEffect, useId, useState } from "react";
import { Skeleton } from "@/components/ui/skeleton";
import {
  NOTE_FONT_OPTIONS,
  NOTE_WIDTH_OPTIONS,
  noteFont,
  noteWidth,
} from "@/features/documents/reading";
import { tocPosition } from "@/features/documents/toc";
import { getHighlighter, resolveTheme, SYNTAX_THEMES } from "@/features/editor/highlight";
import { useClientConfig } from "@/lib/api/config";
import type { Preferences, PreferencesPatch } from "@/lib/api/types";
import { CheckRow, Section, SelectRow } from "./pref-ui";
import { TOC_OPTIONS } from "./toc-options";

// Keep in sync with the note_text_size range (10-32) in the Go backend.
const TEXT_SIZES = Array.from({ length: 23 }, (_, i) => i + 10);

const NOTE_SIZE_OPTIONS = TEXT_SIZES.map((n) => ({
  value: String(n),
  label: `${n} px${n === 16 ? " (default)" : ""}`,
}));

/** 0 = follow the note text size. */
const EDITOR_SIZE_OPTIONS = [
  { value: "0", label: "Same as note text" },
  ...TEXT_SIZES.map((n) => ({ value: String(n), label: `${n} px` })),
];

/** "github-dark" → "GitHub Dark", "one-dark-pro" → "One Dark Pro". */
export function syntaxThemeLabel(name: string): string {
  return name
    .split("-")
    .map((w) => (w === "github" ? "GitHub" : w.charAt(0).toUpperCase() + w.slice(1)))
    .join(" ");
}

const SYNTAX_THEME_OPTIONS = SYNTAX_THEMES.map((t) => ({ value: t, label: syntaxThemeLabel(t) }));

export function ReadingSection({
  prefs,
  save,
}: {
  prefs: Preferences;
  save: (patch: PreferencesPatch) => void;
}) {
  const id = useId();
  const embeds = useClientConfig().data?.embeds.length ?? 0;
  return (
    <Section title="Reading & editor" description="How notes look when you read and write them.">
      <SelectRow
        label="Note width"
        hint="How wide the text of an open note gets. Full uses all the room there is."
        value={noteWidth(prefs.note_width)}
        options={NOTE_WIDTH_OPTIONS}
        onChange={(v) => save({ note_width: v })}
      />
      <SelectRow
        label="Note font"
        hint="For the text of notes, not for code or the editor."
        value={noteFont(prefs.note_font)}
        options={NOTE_FONT_OPTIONS}
        onChange={(v) => save({ note_font: v })}
      />
      <SelectRow
        label="Note text size"
        hint="Open notes and the editor's preview."
        value={String(prefs.note_text_size)}
        options={NOTE_SIZE_OPTIONS}
        onChange={(v) => save({ note_text_size: Number(v) })}
      />
      <SelectRow
        label="Editor text size"
        hint="The Markdown you type."
        value={String(prefs.editor_text_size)}
        options={EDITOR_SIZE_OPTIONS}
        onChange={(v) => save({ editor_text_size: Number(v) })}
      />
      <CheckRow
        id={`${id}-lines`}
        label="Line numbers"
        hint="Shows line numbers in the editor."
        checked={prefs.editor_line_numbers}
        onChange={(c) => save({ editor_line_numbers: c })}
      />
      <CheckRow
        id={`${id}-wrap`}
        label="Word wrap"
        hint="Wraps long lines in the editor. Turn it off to scroll sideways instead."
        checked={prefs.editor_word_wrap}
        onChange={(c) => save({ editor_word_wrap: c })}
      />
      <CheckRow
        id={`${id}-autosave`}
        label="Autosave"
        hint="Saves your note as you type. Turn it off to save only when you press Save or Ctrl/Cmd+S."
        checked={prefs.autosave}
        onChange={(c) => save({ autosave: c })}
      />
      <div className="flex flex-col pb-3">
        <SelectRow
          label="Markdown syntax theme"
          hint="Colors of the editor and of code blocks in notes."
          value={resolveTheme(prefs.syntax_theme)}
          options={SYNTAX_THEME_OPTIONS}
          onChange={(v) => save({ syntax_theme: v })}
        />
        <ThemePreview theme={prefs.syntax_theme} size={prefs.note_text_size} />
      </div>
      <SelectRow
        label="Table of contents"
        hint="Beside notes with 3 or more headings, on wide screens."
        value={tocPosition(prefs.toc_position)}
        options={TOC_OPTIONS}
        onChange={(v) => save({ toc_position: v })}
      />
      {embeds > 0 && (
        <CheckRow
          id={`${id}-embeds`}
          label="Load embeds automatically"
          hint="Videos and documents from other sites load as you scroll to them, without a click on Load. Those sites then learn that you opened the note."
          checked={prefs.embeds_autoload}
          onChange={(c) => save({ embeds_autoload: c })}
        />
      )}
    </Section>
  );
}

const SAMPLE = `# Release notes
const greet = (name: string) => \`Hello, \${name}!\`;
export default { version: 2, tags: ["docs", "md"] };`;

/** The sample rendered with the chosen theme (shiki loads lazily, like in the preview). */
function ThemePreview({ theme, size }: { theme: string; size: number }) {
  const [html, setHtml] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    getHighlighter(theme, ["typescript"]).then(
      (h) => {
        if (live) setHtml(h.codeToHtml(SAMPLE, { lang: "typescript", theme: resolveTheme(theme) }));
      },
      () => {
        if (live) setHtml(null);
      },
    );
    return () => {
      live = false;
    };
  }, [theme]);
  if (html === null) return <Skeleton className="h-20" />;
  return (
    <div
      className="overflow-x-auto rounded-md border [&_pre]:p-3"
      style={{ fontSize: `${Math.min(size, 18)}px` }}
      role="img"
      aria-label="Syntax theme preview"
      // biome-ignore lint/security/noDangerouslySetInnerHtml: shiki output for a constant sample
      dangerouslySetInnerHTML={{ __html: html }}
    />
  );
}
