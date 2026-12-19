import { useId, useState } from "react";
import { Button } from "@/components/ui/button";
import type { AdminActivityDay } from "@/lib/api/types";
import {
  ACTIVITY_RANGES,
  ACTIVITY_SERIES,
  type ActivityKey,
  type ActivityRange,
  type Bar,
  barPath,
  formatDay,
  lastDays,
  layoutBars,
  niceMax,
  total,
} from "./activity-chart";

const W = 300;
const H = 72;

const numberFormat = new Intl.NumberFormat();
const fmt = (n: number) => numberFormat.format(n);

/**
 * Dashboard activity (v6.0.0): sign-ins, created and edited notes per UTC
 * day as three small bar charts sharing the day axis (one measure each, so
 * no colour legend), the last 7 or 30 days. Plain SVG in theme colours; each
 * day has a hover title, and a screen-reader table holds every number.
 */
export function ActivityChart({ days }: { days: readonly AdminActivityDay[] }) {
  const id = useId();
  const [range, setRange] = useState<ActivityRange>(7);
  const shown = lastDays(days, range);
  const first = shown[0]?.day;
  const last = shown[shown.length - 1]?.day;

  return (
    <div className="flex flex-col gap-3 rounded-xl border bg-card p-4 text-card-foreground shadow-sm">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h4 id={`${id}-title`} className="font-medium text-sm">
            Activity
          </h4>
          <p className="text-muted-foreground text-xs">Per day (UTC), from the activity log.</p>
        </div>
        <fieldset className="flex gap-1" aria-label="Period">
          {ACTIVITY_RANGES.map((r) => (
            <Button
              key={r}
              size="sm"
              variant={r === range ? "secondary" : "ghost"}
              aria-pressed={r === range}
              onClick={() => setRange(r)}
            >
              {r} days
            </Button>
          ))}
        </fieldset>
      </div>
      <div className="grid gap-4 sm:grid-cols-3">
        {ACTIVITY_SERIES.map((s) => (
          <SeriesChart key={s.key} days={shown} series={s} />
        ))}
      </div>
      {first && last && (
        <div className="flex justify-between text-muted-foreground text-xs tabular-nums">
          <span>{formatDay(first)}</span>
          <span>{formatDay(last)}</span>
        </div>
      )}
      <table className="sr-only" aria-labelledby={`${id}-title`}>
        <thead>
          <tr>
            <th scope="col">Day</th>
            {ACTIVITY_SERIES.map((s) => (
              <th key={s.key} scope="col">
                {s.label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {shown.map((d) => (
            <tr key={d.day}>
              <th scope="row">{formatDay(d.day)}</th>
              {ACTIVITY_SERIES.map((s) => (
                <td key={s.key}>{d[s.key]}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** With few days the slots are wide: draw the bar at 60% of its slot, centred. */
function narrow(b: Bar, n: number): Bar {
  if (n > 10) return b;
  const w = b.w * 0.6;
  return { ...b, x: b.x + (b.w - w) / 2, w };
}

function SeriesChart({
  days,
  series,
}: {
  days: readonly AdminActivityDay[];
  series: { key: ActivityKey; label: string; unit: string };
}) {
  const values = days.map((d) => d[series.key]);
  const bars = layoutBars(values, W, H, days.length > 10 ? 2 : 4);
  const sum = total(days, series.key);
  const top = niceMax(Math.max(0, ...values));
  const peak = Math.max(0, ...values);
  const label = `${series.label}: ${fmt(sum)} in the last ${days.length} days${
    peak > 0 ? `, at most ${fmt(peak)} a day` : ""
  }.`;

  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-baseline justify-between gap-2">
        <span className="text-muted-foreground text-sm">{series.label}</span>
        <span className="font-semibold text-xl tabular-nums leading-none">{fmt(sum)}</span>
      </div>
      <div className="flex gap-1.5">
        {/* The scale: top of the dashed line and the baseline. */}
        <div
          className="flex flex-col justify-between text-right text-[10px] text-muted-foreground tabular-nums leading-none"
          aria-hidden
        >
          <span>{fmt(top)}</span>
          <span>0</span>
        </div>
        <svg
          viewBox={`0 0 ${W} ${H}`}
          className="h-auto min-w-0 flex-1 overflow-visible"
          role="img"
          aria-label={label}
        >
          <title>{label}</title>
          <line
            x1={0}
            x2={W}
            y1={0}
            y2={0}
            className="stroke-border"
            strokeDasharray="2 3"
            vectorEffect="non-scaling-stroke"
          />
          <line
            x1={0}
            x2={W}
            y1={H}
            y2={H}
            className="stroke-border"
            vectorEffect="non-scaling-stroke"
          />
          {bars.map((b, i) => {
            const d = days[i];
            if (!d) return null;
            return (
              <g key={d.day} className="group">
                <rect
                  x={b.x}
                  y={0}
                  width={b.w}
                  height={H}
                  className="fill-transparent group-hover:fill-muted"
                />
                {b.h > 0 && <path d={barPath(narrow(b, days.length))} className="fill-primary" />}
                <title>{`${formatDay(d.day)}: ${fmt(values[i] ?? 0)} ${series.unit}`}</title>
              </g>
            );
          })}
        </svg>
      </div>
    </div>
  );
}
