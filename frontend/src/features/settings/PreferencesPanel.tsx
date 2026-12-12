import { type ReactNode, useEffect, useId, useState } from "react";
import { toast } from "sonner";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { tocPosition } from "@/features/documents/toc";
import { getHighlighter, resolveTheme, SYNTAX_THEMES } from "@/features/editor/highlight";
import { isTheme } from "@/features/theme/theme";
import { useThemePreference } from "@/features/theme/theme-provider";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences, useUpdatePreferences } from "@/lib/api/preferences";
import type { Preferences, PreferencesPatch } from "@/lib/api/types";
import { formatDate, formatTime } from "@/lib/datetime";

// Keep in sync with config.DateFormats / TimeFormats / FirstDays and the
// note_text_size range (10-32) in the Go backend.
const DATE_FORMATS = ["DD.MM.YYYY", "YYYY-MM-DD", "MM/DD/YYYY"] as const;
const TEXT_SIZES = Array.from({ length: 23 }, (_, i) => i + 10);

const TOC_OPTIONS = [
  { value: "right", label: "Right" },
  { value: "left", label: "Left" },
  { value: "off", label: "Off" },
] as const;

const THEME_OPTIONS = [
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
  { value: "system", label: "System" },
] as const;

/** "github-dark" → "GitHub Dark", "one-dark-pro" → "One Dark Pro". */
export function syntaxThemeLabel(name: string): string {
  return name
    .split("-")
    .map((w) => (w === "github" ? "GitHub" : w.charAt(0).toUpperCase() + w.slice(1)))
    .join(" ");
}

/** A label + hint on the left, a control on the right (stacked on narrow screens). */
function Row({
  label,
  hint,
  htmlFor,
  children,
}: {
  label: string;
  hint?: ReactNode;
  htmlFor?: string;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-2 py-3 sm:flex-row sm:items-center sm:justify-between sm:gap-6">
      <div className="flex flex-col gap-0.5">
        <Label htmlFor={htmlFor}>{label}</Label>
        {hint && <p className="text-muted-foreground text-xs">{hint}</p>}
      </div>
      <div className="shrink-0">{children}</div>
    </div>
  );
}

const onSaveError = (e: unknown) => toast.error(apiErrorMessage(e, "Could not save the setting."));

export function PreferencesPanel() {
  const prefs = usePreferences();
  if (prefs.isPending) {
    return (
      <div className="flex flex-col gap-6">
        <Skeleton className="h-64" />
        <Skeleton className="h-56" />
      </div>
    );
  }
  if (prefs.isError) {
    return (
      <p className="text-destructive text-sm" role="alert">
        {apiErrorMessage(prefs.error, "Could not load your preferences.")}
      </p>
    );
  }
  return <PreferencesForm prefs={prefs.data} />;
}

function PreferencesForm({ prefs }: { prefs: Preferences }) {
  const id = useId();
  const update = useUpdatePreferences();
  const { theme, setTheme } = useThemePreference({ onError: onSaveError });
  const save = (patch: PreferencesPatch) => update.mutate(patch, { onError: onSaveError });
  const now = Date.now();

  return (
    <div className="flex flex-col gap-6">
      <Card>
        <CardHeader>
          <CardTitle>General</CardTitle>
          <CardDescription>Changes are saved right away.</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col divide-y">
          <Row label="Theme" htmlFor={`${id}-theme`} hint="System follows your device setting.">
            <Select
              value={theme}
              onValueChange={(v) => {
                if (isTheme(v) && v !== theme) setTheme(v);
              }}
            >
              <SelectTrigger id={`${id}-theme`} className="w-56">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {THEME_OPTIONS.map((o) => (
                  <SelectItem key={o.value} value={o.value}>
                    {o.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Row>
          <Row label="Date format" htmlFor={`${id}-date`}>
            <Select value={prefs.date_format} onValueChange={(v) => save({ date_format: v })}>
              <SelectTrigger id={`${id}-date`} className="w-56">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {DATE_FORMATS.map((f) => (
                  <SelectItem key={f} value={f}>
                    {f}
                    <span className="text-muted-foreground">{formatDate(now, f)}</span>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Row>
          <Row label="Time format" htmlFor={`${id}-time`}>
            <Select
              value={prefs.time_format}
              onValueChange={(v) => {
                if (v === "24h" || v === "12h") save({ time_format: v });
              }}
            >
              <SelectTrigger id={`${id}-time`} className="w-56">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="24h">
                  24-hour <span className="text-muted-foreground">{formatTime(now, "24h")}</span>
                </SelectItem>
                <SelectItem value="12h">
                  12-hour <span className="text-muted-foreground">{formatTime(now, "12h")}</span>
                </SelectItem>
              </SelectContent>
            </Select>
          </Row>
          <Row label="First day of the week" htmlFor={`${id}-week`}>
            <Select
              value={prefs.first_day_of_week}
              onValueChange={(v) => {
                if (v === "monday" || v === "sunday") save({ first_day_of_week: v });
              }}
            >
              <SelectTrigger id={`${id}-week`} className="w-56">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="monday">Monday</SelectItem>
                <SelectItem value="sunday">Sunday</SelectItem>
              </SelectContent>
            </Select>
          </Row>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Notes</CardTitle>
          <CardDescription>How the editor and the preview behave and look.</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col divide-y">
          <div className="flex items-start gap-3 py-3">
            <Checkbox
              id={`${id}-autosave`}
              checked={prefs.autosave}
              onCheckedChange={(c) => save({ autosave: c === true })}
              className="mt-0.5"
            />
            <div className="flex flex-col gap-0.5">
              <Label htmlFor={`${id}-autosave`}>Autosave</Label>
              <p className="text-muted-foreground text-xs">
                Saves your note as you type. Turn it off to save only when you press Save or
                Ctrl/Cmd+S.
              </p>
            </div>
          </div>
          <Row label="Note text size" htmlFor={`${id}-size`} hint="Editor and preview.">
            <Select
              value={String(prefs.note_text_size)}
              onValueChange={(v) => save({ note_text_size: Number(v) })}
            >
              <SelectTrigger id={`${id}-size`} className="w-56">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {TEXT_SIZES.map((n) => (
                  <SelectItem key={n} value={String(n)}>
                    {n} px{n === 16 ? " (default)" : ""}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Row>
          <Row
            label="Table of contents"
            htmlFor={`${id}-toc`}
            hint="Beside notes with 3 or more headings, on wide screens."
          >
            <Select
              value={tocPosition(prefs.toc_position)}
              onValueChange={(v) => {
                if (v === "right" || v === "left" || v === "off") save({ toc_position: v });
              }}
            >
              <SelectTrigger id={`${id}-toc`} className="w-56">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {TOC_OPTIONS.map((o) => (
                  <SelectItem key={o.value} value={o.value}>
                    {o.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Row>
          <div className="flex flex-col gap-3 py-3">
            <Row
              label="Markdown syntax theme"
              htmlFor={`${id}-syntax`}
              hint="Colors of the editor and of code blocks in the preview."
            >
              <Select
                value={resolveTheme(prefs.syntax_theme)}
                onValueChange={(v) => save({ syntax_theme: v })}
              >
                <SelectTrigger id={`${id}-syntax`} className="w-56">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {SYNTAX_THEMES.map((t) => (
                    <SelectItem key={t} value={t}>
                      {syntaxThemeLabel(t)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Row>
            <ThemePreview theme={prefs.syntax_theme} size={prefs.note_text_size} />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Notifications</CardTitle>
          <CardDescription>
            How the bell in the top bar tells you about @mentions and edits.
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col divide-y">
          <div className="flex items-start gap-3 py-3">
            <Checkbox
              id={`${id}-silent`}
              checked={prefs.silent_notifications}
              onCheckedChange={(c) => save({ silent_notifications: c === true })}
              className="mt-0.5"
            />
            <div className="flex flex-col gap-0.5">
              <Label htmlFor={`${id}-silent`}>Silent mode</Label>
              <p className="text-muted-foreground text-xs">
                Notifications still arrive in the bell's list, but without the red badge. Whatever
                arrives while silent mode is on stays quiet after you turn it off.
              </p>
            </div>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Privacy</CardTitle>
          <CardDescription>What others can see about your reading.</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col divide-y">
          <div className="flex items-start gap-3 py-3">
            <Checkbox
              id={`${id}-insights`}
              checked={prefs.viewer_insights}
              onCheckedChange={(c) => save({ viewer_insights: c === true })}
              className="mt-0.5"
            />
            <div className="flex flex-col gap-0.5">
              <Label htmlFor={`${id}-insights`}>Viewer insights</Label>
              <p className="text-muted-foreground text-xs">
                Records which notes you read, so people who can edit a note see that you read it and
                when, and shows you who read the notes you can edit. Turn it off to stop recording
                and hide your past reads; you then don't see viewers either.
              </p>
            </div>
          </div>
        </CardContent>
      </Card>
    </div>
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
