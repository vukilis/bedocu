import { TriangleAlertIcon } from "lucide-react";
import { useId, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  checkAccent,
  DARK_BG,
  LIGHT_BG,
  MIN_TEXT_CONTRAST,
  MIN_UI_CONTRAST,
} from "@/features/theme/contrast";
import { formatRatio, normalizeHex } from "./accent-form";

export interface AccentPatch {
  accent_color?: string;
  accent_text_color?: string;
}

interface Props {
  /** Saved values ("" = the default named by resetLabel). */
  accent: string;
  text: string;
  /** Shown in the colour inputs while a value is "" (they can't be empty). */
  fallbackAccent: string;
  /** Saves a patch; "" resets a colour. */
  onSave: (patch: AccentPatch) => void;
  pending: boolean;
  /** What "" means here, e.g. "Use workspace default". */
  resetLabel: string;
}

/**
 * Accent colour and accent text colour: a colour input and a hex field each,
 * a live preview and the contrast check (text on accent below 4.5:1 blocks
 * Apply; accent against the light or dark page below 3:1 warns).
 * Remount (key) when the saved values change to drop the draft.
 */
export function AccentFields({ accent, text, fallbackAccent, onSave, pending, resetLabel }: Props) {
  const id = useId();
  const [accentInput, setAccentInput] = useState(accent);
  const [textInput, setTextInput] = useState(text);
  const a = normalizeHex(accentInput);
  const t = normalizeHex(textInput);
  const check = a && t ? checkAccent(a, t) : null;
  const dirty = a !== accent || t !== text;
  const invalid = a === null || t === null;
  const blocked = invalid || check?.blocking === true;

  function apply() {
    if (blocked || a === null || t === null) return;
    const patch: AccentPatch = {};
    if (a !== accent) patch.accent_color = a;
    if (t !== text) patch.accent_text_color = t;
    onSave(patch);
  }

  return (
    <div className="flex flex-col gap-3 py-3">
      <ColorField
        id={`${id}-accent`}
        label="Accent colour"
        hint="Buttons, links in the sidebar and focus rings."
        input={accentInput}
        value={a}
        fallback={fallbackAccent}
        saved={accent}
        onInput={setAccentInput}
        onReset={() => {
          setAccentInput("");
          onSave({ accent_color: "" });
        }}
        resetLabel={resetLabel}
        pending={pending}
      />
      <ColorField
        id={`${id}-text`}
        label="Accent text colour"
        hint="Text and icons on the accent colour."
        input={textInput}
        value={t}
        fallback="#ffffff"
        saved={text}
        onInput={setTextInput}
        onReset={() => {
          setTextInput("");
          onSave({ accent_text_color: "" });
        }}
        resetLabel={resetLabel}
        pending={pending}
      />

      <div className="flex flex-wrap items-center gap-3">
        <span
          className="inline-flex h-8 items-center rounded-md px-3 font-medium text-sm"
          style={{
            backgroundColor: a || fallbackAccent,
            color: t || "#ffffff",
          }}
          aria-hidden="true"
        >
          Sample button
        </span>
        {check && (
          <span className="text-muted-foreground text-xs">
            Text contrast {formatRatio(check.text)} (needs {MIN_TEXT_CONTRAST}:1)
          </span>
        )}
      </div>

      <div aria-live="polite" className="flex flex-col gap-1 text-xs">
        {(a === null || t === null) && (
          <p className="text-destructive">Use a colour like #1d4ed8.</p>
        )}
        {check?.blocking && (
          <p className="text-destructive">
            The text is hard to read on this accent ({formatRatio(check.text)}). Pick colours with
            at least {MIN_TEXT_CONTRAST}:1 contrast to save them.
          </p>
        )}
        {check?.warnings.map((w) => (
          <p key={w} className="flex items-center gap-1 text-amber-700 dark:text-amber-400">
            <TriangleAlertIcon className="size-3.5 shrink-0" aria-hidden="true" />
            The accent is faint on the {w} background (
            {formatRatio(w === "light" ? check.light : check.dark)} against{" "}
            {w === "light" ? LIGHT_BG : DARK_BG}, {MIN_UI_CONTRAST}:1 recommended).
          </p>
        ))}
        {!invalid && !check && (a || t) && (
          <p className="text-muted-foreground">
            Set both colours to check their contrast; the other one comes from the theme.
          </p>
        )}
      </div>

      {dirty && (
        <div className="flex gap-2">
          <Button size="sm" onClick={apply} disabled={blocked || pending}>
            Apply colours
          </Button>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              setAccentInput(accent);
              setTextInput(text);
            }}
          >
            Cancel
          </Button>
        </div>
      )}
    </div>
  );
}

function ColorField({
  id,
  label,
  hint,
  input,
  value,
  fallback,
  saved,
  onInput,
  onReset,
  resetLabel,
  pending,
}: {
  id: string;
  label: string;
  hint: string;
  input: string;
  value: string | null;
  fallback: string;
  saved: string;
  onInput: (v: string) => void;
  onReset: () => void;
  resetLabel: string;
  pending: boolean;
}) {
  return (
    <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between sm:gap-6">
      <div className="flex flex-col gap-0.5">
        <Label htmlFor={id}>{label}</Label>
        <p className="text-muted-foreground text-xs">{hint}</p>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        <input
          type="color"
          aria-label={`${label} picker`}
          value={value || fallback}
          onChange={(e) => onInput(e.target.value)}
          className="h-8 w-10 cursor-pointer rounded-md border bg-transparent p-0.5"
        />
        <Input
          id={id}
          value={input}
          onChange={(e) => onInput(e.target.value)}
          placeholder="Default"
          spellCheck={false}
          autoComplete="off"
          aria-invalid={value === null}
          className="h-8 w-28 font-mono text-sm"
        />
        <Button
          size="sm"
          variant="ghost"
          onClick={onReset}
          disabled={pending || (saved === "" && input === "")}
          title={resetLabel}
        >
          Reset
        </Button>
      </div>
    </div>
  );
}
