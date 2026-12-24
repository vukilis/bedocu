import { RotateCcwIcon } from "lucide-react";
import { useId } from "react";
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
import { DOC_TYPES } from "@/features/documents/doc-types";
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
import { CheckRow, onSaveError, Row, Section, SelectRow } from "./pref-ui";
import { ReadingSection } from "./ReadingSection";
import { StartViewPicker } from "./StartViewPicker";
import { TabsSection } from "./TabsSection";

// Keep in sync with config.DateFormats / TimeFormats / FirstDays in the Go backend.
const DATE_FORMATS = ["DD.MM.YYYY", "YYYY-MM-DD", "MM/DD/YYYY"] as const;

const SIDEBAR_DENSITY_OPTIONS = [
  { value: "normal", label: "Normal" },
  { value: "compact", label: "Compact" },
] as const;

const NOTE_TYPE_OPTIONS = DOC_TYPES.map(({ type, label }) => ({ value: type, label }));

const THEME_OPTIONS = [
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
  { value: "system", label: "System" },
] as const;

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
        <CheckRow
          id={`${id}-sidebar-calendar`}
          label="Calendar in the sidebar"
          hint="Shows the small month calendar above your projects."
          checked={prefs.sidebar_calendar}
          onChange={(c) => save({ sidebar_calendar: c })}
        />
        <CheckRow
          id={`${id}-sidebar-templates`}
          label="Templates in the sidebar"
          hint="Shows the list of templates below your projects. Templates also stay in Settings → Templates and in the New Note menu."
          checked={prefs.sidebar_templates}
          onChange={(c) => save({ sidebar_templates: c })}
        />
        <SelectRow
          label="Sidebar density"
          hint="Compact makes the rows lower, so more projects and notes fit."
          value={prefs.sidebar_density}
          options={SIDEBAR_DENSITY_OPTIONS}
          onChange={(v) => save({ sidebar_density: v })}
        />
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

      <ReadingSection prefs={prefs} save={save} />
      <TabsSection prefs={prefs} save={save} />

      <Section title="Behavior" description="What the app opens, new notes and viewer insights.">
        <Row label="Start view" htmlFor={`${id}-start`} hint="What opening the app shows.">
          <StartViewPicker
            id={`${id}-start`}
            value={prefs.start_view}
            onChange={(v) => save({ start_view: v })}
          />
        </Row>
        <SelectRow
          label="Default note type"
          hint="What New Note starts with. You can still change the type in the editor."
          value={prefs.new_note_type}
          options={NOTE_TYPE_OPTIONS}
          onChange={(v) => save({ new_note_type: v })}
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
            How the app looks and behaves for you. They follow you to every device.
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
