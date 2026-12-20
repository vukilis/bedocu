// A date field that honours the first_day_of_week preference: a button
// showing the date (in the user's date format) that opens a month grid.
// Value and onChange use "YYYY-MM-DD" ("" = none), like <input type="date">.
import CalendarIcon from "lucide-react/icons/calendar";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { usePreferences } from "@/lib/api/preferences";
import {
  type DayKey,
  dayStartMs,
  isDayKey,
  type MonthKey,
  monthOf,
  todayKey,
} from "@/lib/calendar";
import { formatDate } from "@/lib/datetime";
import { cn } from "@/lib/utils";
import { MonthGrid } from "./MonthGrid";

export interface DatePickerProps {
  id?: string;
  value: string;
  onChange: (value: string) => void;
  /** Earliest / latest day that can be picked ("YYYY-MM-DD"). */
  min?: string;
  max?: string;
  /** Offer a Clear button (filters). */
  clearable?: boolean;
  placeholder?: string;
  className?: string;
  "aria-invalid"?: boolean;
  disabled?: boolean;
}

export function DatePicker({
  id,
  value,
  onChange,
  min,
  max,
  clearable = false,
  placeholder = "Pick a date",
  className,
  "aria-invalid": invalid,
  disabled,
}: DatePickerProps) {
  const prefs = usePreferences().data;
  const weekStart = prefs?.first_day_of_week ?? "monday";
  const [open, setOpen] = useState(false);
  const valid = isDayKey(value) ? value : "";
  const [month, setMonth] = useState<MonthKey>(() => monthOf(valid || todayKey()));
  const minKey = min && isDayKey(min) ? min : undefined;
  const maxKey = max && isDayKey(max) ? max : undefined;
  const isDisabled = (d: DayKey) =>
    (minKey !== undefined && d < minKey) || (maxKey !== undefined && d > maxKey);

  return (
    <Popover
      open={open}
      onOpenChange={(o) => {
        if (o) setMonth(monthOf(valid || todayKey()));
        setOpen(o);
      }}
    >
      <PopoverTrigger asChild>
        <Button
          id={id}
          type="button"
          variant="outline"
          disabled={disabled}
          aria-invalid={invalid || undefined}
          className={cn(
            "justify-start px-3 font-normal",
            !valid && "text-muted-foreground",
            className,
          )}
        >
          <CalendarIcon className="text-muted-foreground" />
          <span className="truncate">
            {valid
              ? formatDate(dayStartMs(valid), prefs?.date_format ?? "DD.MM.YYYY")
              : placeholder}
          </span>
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-auto min-w-64 p-3">
        <MonthGrid
          label="Choose a date"
          month={month}
          onMonthChange={setMonth}
          weekStart={weekStart}
          selected={valid ? { from: valid, to: valid } : null}
          isDisabled={isDisabled}
          autoFocus
          onSelect={(r) => {
            onChange(r.from);
            setOpen(false);
          }}
        />
        <div className="mt-2 flex justify-between gap-2">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={isDisabled(todayKey())}
            onClick={() => {
              onChange(todayKey());
              setOpen(false);
            }}
          >
            Today
          </Button>
          {clearable && valid && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => {
                onChange("");
                setOpen(false);
              }}
            >
              Clear
            </Button>
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}
