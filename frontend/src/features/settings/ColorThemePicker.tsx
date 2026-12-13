import { CheckIcon } from "lucide-react";
import { useId } from "react";
import { COLOR_THEMES } from "@/features/theme/palettes";
import type { ColorTheme } from "@/lib/api/types";
import { cn } from "@/lib/utils";

/** Swatches of the colour themes as native radios (arrow keys move and pick). */
export function ColorThemePicker({
  value,
  onChange,
  label,
}: {
  value: ColorTheme;
  onChange: (v: ColorTheme) => void;
  label: string;
}) {
  const name = useId();
  return (
    <fieldset className="flex flex-wrap gap-2">
      <legend className="sr-only">{label}</legend>
      {COLOR_THEMES.map((t) => {
        const checked = t.value === value;
        return (
          <label
            key={t.value}
            className={cn(
              "flex cursor-pointer flex-col items-center gap-1 rounded-md p-1 text-xs has-focus-visible:ring-2 has-focus-visible:ring-ring",
              checked ? "text-foreground" : "text-muted-foreground hover:text-foreground",
            )}
          >
            <input
              type="radio"
              name={name}
              value={t.value}
              checked={checked}
              onChange={() => onChange(t.value)}
              className="sr-only"
            />
            <span
              className={cn(
                "flex size-8 items-center justify-center rounded-full border-2",
                checked ? "border-foreground" : "border-transparent",
              )}
              style={{ backgroundColor: t.swatch }}
              aria-hidden="true"
            >
              {checked && <CheckIcon className="size-4 text-white" />}
            </span>
            {t.label}
          </label>
        );
      })}
    </fieldset>
  );
}
