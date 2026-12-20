// One month as a 6×7 grid (ARIA grid pattern): used by the calendar page,
// the sidebar mini calendar and the DatePicker. Click selects a day;
// with `range`, shift-click or a mouse drag selects a range. Keyboard:
// arrows / Home / End / PageUp / PageDown move focus (crossing into another
// month switches it), Enter or Space selects, Shift+Enter extends.
import BellIcon from "lucide-react/icons/bell";
import ChevronLeftIcon from "lucide-react/icons/chevron-left";
import ChevronRightIcon from "lucide-react/icons/chevron-right";
import { type KeyboardEvent, type ReactNode, useEffect, useId, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  addMonthsToMonth,
  type DayKey,
  type DayRange,
  dayLabel,
  inRange,
  type MonthKey,
  monthGrid,
  monthLabel,
  monthOf,
  moveFocus,
  normalizeRange,
  todayKey,
  type WeekStart,
  weekdayNames,
} from "@/lib/calendar";
import { cn } from "@/lib/utils";

export interface MonthGridProps {
  month: MonthKey;
  onMonthChange: (month: MonthKey) => void;
  weekStart: WeekStart;
  selected: DayRange | null;
  /** A single day comes as {from: day, to: day}. */
  onSelect: (range: DayRange, how: "click" | "extend" | "drag") => void;
  /** Allow shift-click, Shift+Enter and drag to select a range. */
  range?: boolean;
  /** Notes per day; days missing = 0. */
  counts?: Record<DayKey, number>;
  /** Unread notifications per day (when they arrived); marked in the corner. */
  unread?: Record<DayKey, number>;
  isDisabled?: (day: DayKey) => boolean;
  size?: "sm" | "lg";
  /** Accessible name of the grid, e.g. "Calendar". */
  label: string;
  /** Focus the selected (or today's) day on mount (popovers). */
  autoFocus?: boolean;
  /** Extra controls next to the month navigation (e.g. a Today button). */
  actions?: ReactNode;
}

function initialFocus(month: MonthKey, selected: DayRange | null): DayKey {
  if (selected && monthOf(selected.from) === month) return selected.from;
  const today = todayKey();
  if (monthOf(today) === month) return today;
  return `${month}-01`;
}

export function MonthGrid({
  month,
  onMonthChange,
  weekStart,
  selected,
  onSelect,
  range = false,
  counts,
  unread,
  isDisabled,
  size = "sm",
  label,
  autoFocus = false,
  actions,
}: MonthGridProps) {
  const headingId = useId();
  const days = monthGrid(month, weekStart);
  const today = todayKey();
  const [focused, setFocused] = useState<DayKey>(() => initialFocus(month, selected));
  // The focused day follows the month when it changes from outside.
  const shown = days.includes(focused) ? focused : initialFocus(month, selected);
  const gridRef = useRef<HTMLTableElement>(null);
  const moveFocusRef = useRef(autoFocus);
  const anchor = useRef<DayKey | null>(selected?.from ?? null);
  const drag = useRef<{ start: DayKey; moved: boolean } | null>(null);
  // A single day selected from outside (Today, a link) becomes the anchor of shift-click.
  const single = selected && selected.from === selected.to ? selected.from : null;
  useEffect(() => {
    if (single) anchor.current = single;
  }, [single]);

  useEffect(() => {
    if (!moveFocusRef.current) return;
    moveFocusRef.current = false;
    gridRef.current?.querySelector<HTMLButtonElement>(`[data-day="${shown}"]`)?.focus();
  });

  useEffect(() => {
    const end = () => {
      if (drag.current) setTimeout(() => (drag.current = null));
    };
    window.addEventListener("pointerup", end);
    window.addEventListener("pointercancel", end);
    return () => {
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", end);
    };
  }, []);

  const disabled = (d: DayKey) => isDisabled?.(d) ?? false;

  const pick = (day: DayKey, extend: boolean) => {
    if (disabled(day)) return;
    setFocused(day);
    if (extend && range && anchor.current) {
      onSelect(normalizeRange(anchor.current, day), "extend");
      return;
    }
    anchor.current = day;
    onSelect({ from: day, to: day }, "click");
  };

  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>, day: DayKey) => {
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      pick(day, e.shiftKey);
      return;
    }
    const next = moveFocus(day, e.key, weekStart, e.ctrlKey || e.metaKey);
    if (!next) return;
    e.preventDefault();
    setFocused(next);
    moveFocusRef.current = true;
    if (monthOf(next) !== month) onMonthChange(monthOf(next));
    if (e.shiftKey && range && anchor.current && !disabled(next)) {
      onSelect(normalizeRange(anchor.current, next), "extend");
    }
  };

  const weeks: DayKey[][] = [];
  for (let i = 0; i < 42; i += 7) weeks.push(days.slice(i, i + 7));
  const lg = size === "lg";

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center gap-1">
        <h2
          id={headingId}
          aria-live="polite"
          className={cn("min-w-0 flex-1 truncate font-semibold", lg ? "text-lg" : "pl-1 text-sm")}
        >
          {monthLabel(month)}
        </h2>
        {actions}
        <Button
          type="button"
          variant="ghost"
          size={lg ? "icon-sm" : "icon-xs"}
          aria-label="Previous month"
          title="Previous month"
          onClick={() => onMonthChange(addMonthsToMonth(month, -1))}
        >
          <ChevronLeftIcon />
        </Button>
        <Button
          type="button"
          variant="ghost"
          size={lg ? "icon-sm" : "icon-xs"}
          aria-label="Next month"
          title="Next month"
          onClick={() => onMonthChange(addMonthsToMonth(month, 1))}
        >
          <ChevronRightIcon />
        </Button>
      </div>
      <table
        ref={gridRef}
        // biome-ignore lint/a11y/noNoninteractiveElementToInteractiveRole: ARIA grid pattern; the cells hold the focusable buttons
        role="grid"
        aria-label={label}
        aria-describedby={headingId}
        aria-multiselectable={range || undefined}
        className="w-full table-fixed border-collapse select-none"
      >
        <thead>
          <tr>
            {weekdayNames(weekStart).map((w) => (
              <th
                key={w.long}
                scope="col"
                abbr={w.long}
                className={cn(
                  "pb-1 font-normal text-muted-foreground",
                  lg ? "text-xs" : "text-[0.7rem]",
                )}
              >
                {lg ? w.short : w.short.slice(0, 2)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {weeks.map((week) => (
            <tr key={week[0]}>
              {week.map((day) => {
                const count = counts?.[day] ?? 0;
                const unseen = unread?.[day] ?? 0;
                const outside = monthOf(day) !== month;
                const sel = inRange(day, selected);
                const edge = sel && (day === selected?.from || day === selected?.to);
                const off = disabled(day);
                const name = `${dayLabel(day)}${count ? `, ${count} ${count === 1 ? "note" : "notes"}` : ""}${unseen ? `, ${unseen} unread ${unseen === 1 ? "notification" : "notifications"}` : ""}${day === today ? ", today" : ""}`;
                return (
                  // biome-ignore lint/a11y/useAriaPropsSupportedByRole: a td of a role="grid" table is a gridcell
                  <td key={day} aria-selected={sel} className="p-0.5">
                    <button
                      type="button"
                      data-day={day}
                      tabIndex={day === shown ? 0 : -1}
                      aria-label={name}
                      aria-current={day === today ? "date" : undefined}
                      aria-disabled={off || undefined}
                      onKeyDown={(e) => onKeyDown(e, day)}
                      onFocus={() => setFocused(day)}
                      onPointerDown={(e) => {
                        if (!range || e.button !== 0 || e.pointerType !== "mouse" || e.shiftKey)
                          return;
                        if (off) return;
                        drag.current = { start: day, moved: false };
                      }}
                      onPointerEnter={() => {
                        const d = drag.current;
                        if (!d || off || day === d.start) return;
                        d.moved = true;
                        anchor.current = d.start;
                        setFocused(day);
                        onSelect(normalizeRange(d.start, day), "drag");
                      }}
                      onClick={(e) => {
                        if (drag.current?.moved) return;
                        pick(day, e.shiftKey);
                      }}
                      className={cn(
                        "relative flex w-full flex-col rounded-md outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring aria-disabled:cursor-not-allowed aria-disabled:opacity-40",
                        lg
                          ? "h-12 items-start justify-between p-1 text-sm md:h-14"
                          : "h-8 items-center justify-center text-xs",
                        outside && !sel && "text-muted-foreground/60",
                        !sel && !off && "hover:bg-accent",
                        lg && !sel && "border border-transparent hover:border-border",
                        sel && !edge && "bg-primary/15 text-foreground",
                        edge && "bg-primary text-primary-foreground",
                      )}
                    >
                      <span
                        className={cn(
                          "tabular-nums leading-none",
                          lg && "flex size-6 items-center justify-center rounded-full font-medium",
                          day === today && !edge && "font-bold text-primary",
                          day === today && lg && !edge && "ring-1 ring-primary",
                        )}
                      >
                        {Number(day.slice(8))}
                      </span>
                      {unseen > 0 &&
                        (lg ? (
                          <span
                            aria-hidden="true"
                            title={`${unseen} unread ${unseen === 1 ? "notification" : "notifications"}`}
                            className={cn(
                              "absolute top-1 right-1 flex items-center gap-0.5 rounded-full px-1.5 py-0.5 font-medium text-[0.7rem] tabular-nums leading-none",
                              edge
                                ? "bg-primary-foreground text-primary"
                                : "bg-destructive text-white",
                            )}
                          >
                            <BellIcon className="size-3" />
                            {unseen}
                          </span>
                        ) : (
                          <span
                            aria-hidden="true"
                            className={cn(
                              "absolute top-1 right-1 size-1.5 rounded-full",
                              edge ? "bg-primary-foreground" : "bg-destructive",
                            )}
                          />
                        ))}
                      {count > 0 &&
                        (lg ? (
                          <span
                            aria-hidden="true"
                            className={cn(
                              "self-end rounded-full px-1.5 py-0.5 font-medium text-[0.7rem] tabular-nums leading-none",
                              edge
                                ? "bg-primary-foreground/20 text-primary-foreground"
                                : "bg-primary/15 text-primary",
                            )}
                          >
                            {count}
                          </span>
                        ) : (
                          <span
                            aria-hidden="true"
                            className={cn(
                              "absolute bottom-1 size-1 rounded-full",
                              edge ? "bg-primary-foreground" : "bg-primary",
                            )}
                          />
                        ))}
                    </button>
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
