import { RotateCcwIcon } from "lucide-react";
import { useEffect, useId, useState } from "react";
import { toast } from "sonner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Card, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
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
import {
  PINNED_TAB_OPTIONS,
  pinnedTabs,
  TABS_MODE_OPTIONS,
  tabsMode,
} from "@/features/tabs/options";
import { COLOR_THEMES } from "@/features/theme/palettes";
import { isTheme } from "@/features/theme/theme";
import { useThemePreference } from "@/features/theme/theme-provider";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences, useResetPreferences, useUpdatePreferences } from "@/lib/api/preferences";
import type { Preferences, PreferencesPatch } from "@/lib/api/types";
import { formatDate, formatTime } from "@/lib/datetime";
import { AccentFields } from "./AccentFields";
import { BrandingFields } from "./BrandingFields";
import { ColorThemePicker } from "./ColorThemePicker";
import { NotificationSettings } from "./NotificationSettings";
import { CheckRow, onSaveError, Row, Section } from "./pref-ui";
import { StartViewPicker } from "./StartViewPicker";
import { TOC_OPTIONS } from "./toc-options";

// Keep in sync with config.DateFormats / TimeFormats / FirstDays and the
// note_text_size range (10-32) in the Go backend.
const DATE_FORMATS = ["DD.MM.YYYY", "YYYY-MM-DD", "MM/DD/YYYY"] as const;
const TEXT_SIZES = Array.from({ length: 23 }, (_, i) => i + 10);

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
  return (
    <div className="flex flex-col gap-6">
      <ResetCard />
      <PreferencesForm prefs={prefs.data} />
    </div>
  );
}

function PreferencesForm({ prefs }: { prefs: Preferences }) {
  const id = useId();
  const update = useUpdatePreferences();
  const { theme, setTheme } = useThemePreference({ onError: onSaveError });
  const save = (patch: PreferencesPatch) => update.mutate(patch, { onError: onSaveError });
  const now = Date.now();
  const swatch = COLOR_THEMES.find((t) => t.value === prefs.color_theme)?.swatch ?? "#262626";

  return (
    <>
      <Section
        title="Appearance"
        description="Name and description are saved with their Save button, everything else right away."
      >
        <BrandingFields key={`${prefs.brand_name}|${prefs.brand_description}`} prefs={prefs} />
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
        <div className="flex flex-col gap-3 py-3">
          <div className="flex items-start justify-between gap-6">
            <div className="flex flex-col gap-0.5">
              <span className="font-medium text-sm">Colour theme</span>
              <p className="text-muted-foreground text-xs">
                Colours of the whole app, in light and dark.
              </p>
            </div>
            <button
              type="button"
              className="shrink-0 text-muted-foreground text-xs underline-offset-4 hover:text-foreground hover:underline"
              onClick={() => save({ color_theme: "" })}
            >
              Use default
            </button>
          </div>
          <ColorThemePicker
            label="Colour theme"
            value={prefs.color_theme}
            onChange={(v) => save({ color_theme: v })}
          />
        </div>
        <AccentFields
          key={`${prefs.accent_color}|${prefs.accent_text_color}`}
          accent={prefs.accent_color}
          text={prefs.accent_text_color}
          fallbackAccent={swatch}
          onSave={save}
          pending={update.isPending}
          resetLabel="Use the default"
        />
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
        <CheckRow
          id={`${id}-tabs`}
          label="Tabs"
          hint="Shows open notes as tabs above the note. Turn it off to see one note at a time; your tabs are back when you turn it on again. Phones never show tabs."
          checked={prefs.show_tabs}
          onChange={(c) => save({ show_tabs: c })}
        />
        <Row
          label="Tab size"
          htmlFor={`${id}-tabs-mode`}
          hint="Compact makes the tab bar lower and the tabs narrower, so more of them fit."
        >
          <Select
            value={tabsMode(prefs.tabs_mode)}
            disabled={!prefs.show_tabs}
            onValueChange={(v) => save({ tabs_mode: tabsMode(v) })}
          >
            <SelectTrigger id={`${id}-tabs-mode`} className="w-56">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {TABS_MODE_OPTIONS.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {o.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Row>
        <Row
          label="Pinned tabs"
          htmlFor={`${id}-pinned`}
          hint="What a pinned tab above the note shows. Its full title is always in the tooltip."
        >
          <Select
            value={pinnedTabs(prefs.pinned_tabs)}
            disabled={!prefs.show_tabs}
            onValueChange={(v) => save({ pinned_tabs: pinnedTabs(v) })}
          >
            <SelectTrigger id={`${id}-pinned`} className="w-56">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {PINNED_TAB_OPTIONS.map((o) => (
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
      </Section>

      <Section title="Behavior" description="What the app opens and how notes are saved.">
        <Row label="Start view" htmlFor={`${id}-start`} hint="What opening the app shows.">
          <StartViewPicker
            id={`${id}-start`}
            value={prefs.start_view}
            onChange={(v) => save({ start_view: v })}
          />
        </Row>
        <CheckRow
          id={`${id}-autosave`}
          label="Autosave"
          hint="Saves your note as you type. Turn it off to save only when you press Save or Ctrl/Cmd+S."
          checked={prefs.autosave}
          onChange={(c) => save({ autosave: c })}
        />
        <CheckRow
          id={`${id}-insights`}
          label="Viewer insights"
          hint="Records which notes you read, so people who can edit a note see that you read it and when, and shows you who read the notes you can edit. Turn it off to stop recording and hide your past reads; you then don't see viewers either."
          checked={prefs.viewer_insights}
          onChange={(c) => save({ viewer_insights: c })}
        />
      </Section>

      <NotificationSettings prefs={prefs} save={save} />
    </>
  );
}

/** "Reset to defaults": every preference on this page back to its default (shortcuts stay). */
function ResetCard() {
  const reset = useResetPreferences();
  return (
    <Card>
      <CardHeader className="flex flex-row items-start justify-between gap-4">
        <div className="flex flex-col gap-1.5">
          <CardTitle>Preferences</CardTitle>
          <CardDescription>
            Your appearance, behavior and notification settings. They follow you to every device.
          </CardDescription>
        </div>
        <AlertDialog>
          <AlertDialogTrigger asChild>
            <Button variant="outline" size="sm" disabled={reset.isPending}>
              <RotateCcwIcon />
              Reset to defaults
            </Button>
          </AlertDialogTrigger>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>Reset your preferences?</AlertDialogTitle>
              <AlertDialogDescription>
                Every setting on this page goes back to its default, and your own logo, name and
                description are removed.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Cancel</AlertDialogCancel>
              <AlertDialogAction
                onClick={() =>
                  reset.mutate(undefined, {
                    onSuccess: () => toast.success("Preferences reset to the defaults"),
                    onError: onSaveError,
                  })
                }
              >
                Reset
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </CardHeader>
    </Card>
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
