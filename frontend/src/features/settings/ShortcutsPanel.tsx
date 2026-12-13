import { RotateCcwIcon } from "lucide-react";
import { type KeyboardEvent, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences, useUpdatePreferences } from "@/lib/api/preferences";
import {
  comboFromEvent,
  comboProblem,
  formatCombo,
  resolveShortcuts,
  SCOPE_LABELS,
  SHORTCUTS,
  type ShortcutDef,
  type ShortcutId,
  type ShortcutMap,
  type ShortcutScope,
  shortcutOverrides,
} from "@/lib/shortcuts";
import { cn } from "@/lib/utils";

const SCOPES: { scope: ShortcutScope; hint: string }[] = [
  { scope: "global", hint: "Anywhere in the app. Inside the editor, its own shortcuts win." },
  { scope: "read", hint: "While a note's read view is open and you aren't typing." },
  { scope: "sidebar", hint: "On a focused project, collection or folder row." },
  { scope: "editor", hint: "In the note and template editors." },
];

/** Fixed keys, listed so the page shows every shortcut. */
const FIXED: Partial<Record<ShortcutScope, [string, string][]>> = {
  editor: [["Esc", "Leave fullscreen, else close the editor"]],
};

const onSaveError = (e: unknown) => toast.error(apiErrorMessage(e, "Could not save the shortcut."));

/** Settings → Shortcuts: every shortcut with its default and the user's own key. */
export function ShortcutsPanel() {
  const prefs = usePreferences();
  if (prefs.isPending) return <Skeleton className="h-96" />;
  if (prefs.isError) {
    return (
      <p className="text-destructive text-sm" role="alert">
        {apiErrorMessage(prefs.error, "Could not load your shortcuts.")}
      </p>
    );
  }
  return <ShortcutsForm overrides={prefs.data.shortcuts} />;
}

function ShortcutsForm({ overrides }: { overrides: Record<string, string> | undefined }) {
  const current = resolveShortcuts(overrides);
  const update = useUpdatePreferences();
  const save = (next: ShortcutMap, done?: string) =>
    update.mutate(
      { shortcuts: shortcutOverrides(next) },
      { onError: onSaveError, onSuccess: () => done && toast.success(done) },
    );
  const set = (id: ShortcutId, combo: string) => save({ ...current, [id]: combo });
  const changed = Object.keys(shortcutOverrides(current)).length;

  return (
    <div className="flex flex-col gap-6">
      <Card>
        <CardHeader className="flex flex-row items-start justify-between gap-4">
          <div className="flex flex-col gap-1.5">
            <CardTitle>Keyboard shortcuts</CardTitle>
            <CardDescription>
              Click a shortcut and press the new keys. Esc cancels, Backspace turns it off. Changes
              are saved right away and follow you to every device.
            </CardDescription>
          </div>
          <Button
            variant="outline"
            size="sm"
            disabled={changed === 0 || update.isPending}
            onClick={() => save(resolveShortcuts(undefined), "Shortcuts reset to the defaults")}
          >
            <RotateCcwIcon />
            Reset all
          </Button>
        </CardHeader>
      </Card>
      {SCOPES.map(({ scope, hint }) => (
        <Card key={scope}>
          <CardHeader>
            <CardTitle>{SCOPE_LABELS[scope]}</CardTitle>
            <CardDescription>{hint}</CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col divide-y">
            {SHORTCUTS.filter((s) => s.scope === scope).map((def) => (
              <ShortcutRow
                key={def.id}
                def={def}
                current={current}
                busy={update.isPending}
                onSet={(combo) => set(def.id, combo)}
              />
            ))}
            {FIXED[scope]?.map(([keys, label]) => (
              <div key={keys} className="flex items-center justify-between gap-4 py-2.5">
                <span className="text-sm">{label}</span>
                <span className="flex items-center gap-3">
                  <span className="text-muted-foreground text-xs">Fixed</span>
                  <Keys combo={keys} />
                </span>
              </div>
            ))}
          </CardContent>
        </Card>
      ))}
    </div>
  );
}

function Keys({ combo, muted }: { combo: string; muted?: boolean }) {
  return (
    <kbd
      className={cn(
        "rounded border bg-muted/40 px-1.5 py-0.5 font-sans text-xs",
        muted && "text-muted-foreground",
      )}
    >
      {combo}
    </kbd>
  );
}

function ShortcutRow({
  def,
  current,
  busy,
  onSet,
}: {
  def: ShortcutDef & { id: ShortcutId };
  current: ShortcutMap;
  busy: boolean;
  onSet: (combo: string) => void;
}) {
  const [recording, setRecording] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const combo = current[def.id];
  const isDefault = combo === def.combo;

  const stop = () => {
    setRecording(false);
    setProblem(null);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>) => {
    if (!recording) return;
    // Keep the key away from the page's own shortcuts and the browser.
    e.preventDefault();
    e.stopPropagation();
    if (e.repeat) return;
    if (e.key === "Escape") return stop();
    if (e.key === "Tab") return stop();
    if (e.key === "Backspace" || e.key === "Delete") {
      stop();
      if (combo !== "") onSet("");
      return;
    }
    const next = comboFromEvent(e);
    if (!next) return; // a lone modifier: wait for the key
    const why = comboProblem(def.id, next, current);
    if (why) {
      setProblem(`${formatCombo(next)}: ${why}`);
      return;
    }
    stop();
    if (next !== combo) onSet(next);
  };

  return (
    <div className="flex flex-col gap-1 py-2.5">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between sm:gap-6">
        <div className="flex flex-col gap-0.5">
          <span className="text-sm">{def.label}</span>
          {!isDefault && (
            <span className="text-muted-foreground text-xs">Default: {formatCombo(def.combo)}</span>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={busy}
            className={cn(
              "min-w-36 justify-center font-sans",
              recording && "ring-2 ring-ring",
              !isDefault && "border-primary/60",
            )}
            aria-label={`${def.label} shortcut: ${combo ? formatCombo(combo) : "off"}. Press Enter to change.`}
            aria-pressed={recording}
            onClick={() => (recording ? stop() : setRecording(true))}
            onKeyDown={onKeyDown}
            onBlur={stop}
          >
            {recording ? (
              <span className="text-muted-foreground">Press keys…</span>
            ) : combo ? (
              <Keys combo={formatCombo(combo)} />
            ) : (
              <span className="text-muted-foreground">Off</span>
            )}
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className={cn("size-8", isDefault && "invisible")}
            disabled={busy || isDefault}
            title={`Reset to ${formatCombo(def.combo)}`}
            aria-label={`Reset ${def.label} to ${formatCombo(def.combo)}`}
            onClick={() => {
              const why = comboProblem(def.id, def.combo, current);
              if (why) setProblem(`${formatCombo(def.combo)}: ${why}`);
              else {
                setProblem(null);
                onSet(def.combo);
              }
            }}
          >
            <RotateCcwIcon />
          </Button>
        </div>
      </div>
      {problem && (
        <p className="text-destructive text-xs sm:text-right" role="alert">
          {problem}
        </p>
      )}
    </div>
  );
}
