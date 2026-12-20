import { Link, type LinkProps } from "@tanstack/react-router";
import {
  ArchiveIcon,
  BriefcaseIcon,
  ChevronRightIcon,
  DatabaseIcon,
  FileTextIcon,
  FolderIcon,
  GlobeIcon,
  HardDriveIcon,
  HashIcon,
  LayersIcon,
  type LucideIcon,
  MonitorSmartphoneIcon,
  PaperclipIcon,
  PencilLineIcon,
  ShieldIcon,
  TriangleAlertIcon,
  UsersIcon,
  XIcon,
} from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { formatBytes } from "@/features/settings/log-labels";
import { useAdminStats } from "@/lib/api/admin";
import { apiErrorMessage } from "@/lib/api/errors";
import type { AdminStats, AdminStatsStorage, AdminWarning } from "@/lib/api/types";
import { ActivityChart } from "./ActivityChart";
import { WARNING_TABS } from "./activity-chart";
import { storageParts } from "./projects-admin";

/** The numeric counts of the stats answer. */
type CountKey = {
  [K in keyof AdminStats]: AdminStats[K] extends number ? K : never;
}[keyof AdminStats];

interface Tile {
  key: CountKey;
  label: string;
  icon: LucideIcon;
  /** Tailwind classes of the icon badge. */
  tone: string;
  /** Where the thing is managed, if anywhere. */
  link?: Pick<LinkProps, "to" | "search">;
  /** A short second line, e.g. "2 disabled". */
  note?: (s: AdminStats) => string | null;
}

const GROUPS: readonly { label: string; tiles: readonly Tile[] }[] = [
  {
    label: "People",
    tiles: [
      {
        key: "users",
        label: "Users",
        icon: UsersIcon,
        tone: "bg-sky-500/10 text-sky-600 dark:text-sky-400",
        link: { to: "/admin", search: { tab: "users" } },
        note: (s) => (s.users_disabled > 0 ? `${fmt(s.users_disabled)} disabled` : null),
      },
      {
        key: "roles",
        label: "Roles",
        icon: ShieldIcon,
        tone: "bg-violet-500/10 text-violet-600 dark:text-violet-400",
        link: { to: "/admin", search: { tab: "roles" } },
      },
    ],
  },
  {
    label: "Content",
    tiles: [
      {
        key: "projects",
        label: "Projects",
        icon: BriefcaseIcon,
        tone: "bg-amber-500/10 text-amber-600 dark:text-amber-400",
        link: { to: "/admin", search: { tab: "projects" } },
      },
      {
        key: "collections",
        label: "Collections",
        icon: LayersIcon,
        tone: "bg-orange-500/10 text-orange-600 dark:text-orange-400",
        link: { to: "/settings", search: { tab: "collections" } },
      },
      {
        key: "folders",
        label: "Folders",
        icon: FolderIcon,
        tone: "bg-yellow-500/10 text-yellow-600 dark:text-yellow-400",
      },
      {
        key: "documents",
        label: "Documents",
        icon: FileTextIcon,
        tone: "bg-emerald-500/10 text-emerald-600 dark:text-emerald-400",
        note: () => "active, not archived",
      },
      {
        key: "attachments",
        label: "Attachments",
        icon: PaperclipIcon,
        tone: "bg-teal-500/10 text-teal-600 dark:text-teal-400",
        link: { to: "/settings", search: { tab: "attachments" } },
      },
      {
        key: "tags",
        label: "Tags",
        icon: HashIcon,
        tone: "bg-fuchsia-500/10 text-fuchsia-600 dark:text-fuchsia-400",
        link: { to: "/settings", search: { tab: "tags" } },
        note: () => "used in active notes",
      },
      {
        key: "shares",
        label: "Public links",
        icon: GlobeIcon,
        tone: "bg-blue-500/10 text-blue-600 dark:text-blue-400",
        link: { to: "/admin", search: { tab: "shares" } },
        note: () => "live",
      },
      {
        key: "archived",
        label: "Archive",
        icon: ArchiveIcon,
        tone: "bg-rose-500/10 text-rose-600 dark:text-rose-400",
        link: { to: "/settings", search: { tab: "archive" } },
        note: () => "archived documents",
      },
    ],
  },
  {
    label: "Activity",
    tiles: [
      {
        key: "sessions_active",
        label: "Sessions",
        icon: MonitorSmartphoneIcon,
        tone: "bg-indigo-500/10 text-indigo-600 dark:text-indigo-400",
        link: { to: "/admin", search: { tab: "users" } },
        note: () => "signed in, not expired",
      },
      {
        key: "locks_active",
        label: "Being edited",
        icon: PencilLineIcon,
        tone: "bg-fuchsia-500/10 text-fuchsia-600 dark:text-fuchsia-400",
        note: () => "notes open in an editor",
      },
    ],
  },
];

const ENGINE_LABELS: Record<AdminStats["database"]["engine"], string> = {
  sqlite: "SQLite",
  postgres: "PostgreSQL",
  mariadb: "MariaDB",
};

const numberFormat = new Intl.NumberFormat();
const fmt = (n: number) => numberFormat.format(n);

/** Admin → Dashboard: how many of everything the instance holds. */
export function DashboardPanel() {
  const stats = useAdminStats();

  return (
    <section className="flex flex-col gap-6">
      <Card>
        <CardHeader>
          <CardTitle>Dashboard</CardTitle>
          <CardDescription>Everything on this instance, at a glance.</CardDescription>
        </CardHeader>
      </Card>
      {stats.data && stats.data.warnings.length > 0 && <Warnings warnings={stats.data.warnings} />}
      {stats.isError ? (
        <div className="flex flex-col items-center gap-3 py-6 text-center text-sm">
          <p className="text-destructive">{apiErrorMessage(stats.error)}</p>
          <Button variant="outline" size="sm" onClick={() => stats.refetch()}>
            Retry
          </Button>
        </div>
      ) : (
        GROUPS.map((g) => (
          <div key={g.label} className="flex flex-col gap-2">
            <h3 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">
              {g.label}
            </h3>
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
              {g.tiles.map((t) =>
                stats.data ? (
                  <StatTile key={t.key} tile={t} stats={stats.data} />
                ) : (
                  <Skeleton key={t.key} className="h-[6.5rem] rounded-xl" />
                ),
              )}
            </div>
          </div>
        ))
      )}
      {stats.isError ? null : stats.data ? (
        <ActivityChart days={stats.data.activity} />
      ) : (
        <Skeleton className="h-48 rounded-xl" />
      )}
      {stats.isError ? null : (
        <div className="flex flex-col gap-2">
          <h3 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">
            System
          </h3>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
            {stats.data ? (
              <DatabaseTile db={stats.data.database} />
            ) : (
              <Skeleton className="h-[6.5rem] rounded-xl" />
            )}
            {stats.data ? (
              stats.data.storage && <StorageTile storage={stats.data.storage} />
            ) : (
              <Skeleton className="h-[6.5rem] rounded-xl sm:col-span-2 lg:col-span-3" />
            )}
          </div>
        </div>
      )}
    </section>
  );
}

function StatTile({ tile, stats }: { tile: Tile; stats: AdminStats }) {
  const Icon = tile.icon;
  const note = tile.note?.(stats);
  const body = (
    <>
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-muted-foreground text-sm">{tile.label}</span>
        <span
          className={`flex size-8 shrink-0 items-center justify-center rounded-lg ${tile.tone}`}
        >
          <Icon className="size-4" aria-hidden />
        </span>
      </div>
      <div className="font-semibold text-3xl tabular-nums leading-none">{fmt(stats[tile.key])}</div>
      <div className="h-4 truncate text-muted-foreground text-xs">{note}</div>
    </>
  );
  const cls = "flex flex-col gap-2 rounded-xl border bg-card p-4 text-card-foreground shadow-sm";
  return tile.link ? (
    <Link
      {...tile.link}
      className={`${cls} transition-colors hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring`}
    >
      {body}
    </Link>
  ) : (
    <div className={cls}>{body}</div>
  );
}

function DatabaseTile({ db }: { db: AdminStats["database"] }) {
  return (
    <div className="flex flex-col gap-2 rounded-xl border bg-card p-4 text-card-foreground shadow-sm">
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-muted-foreground text-sm">Database</span>
        <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-slate-500/10 text-slate-600 dark:text-slate-400">
          <DatabaseIcon className="size-4" aria-hidden />
        </span>
      </div>
      <div className="truncate font-semibold text-2xl leading-none">
        {ENGINE_LABELS[db.engine] ?? db.engine}
      </div>
      <div className="h-4 truncate text-muted-foreground text-xs tabular-nums">
        {db.version ? `version ${db.version}` : null}
      </div>
    </div>
  );
}

const STORAGE_TONES: Record<keyof AdminStatsStorage, string> = {
  notes: "bg-emerald-500",
  attachments: "bg-teal-500",
  archive: "bg-rose-500",
  database: "bg-slate-500",
  data: "bg-sky-500",
};

/** Disk use (cached up to a minute on the server): one stacked bar and its legend. */
function StorageTile({ storage }: { storage: AdminStatsStorage }) {
  const { total, parts } = storageParts(storage);
  return (
    <div className="flex flex-col gap-2 rounded-xl border bg-card p-4 text-card-foreground shadow-sm sm:col-span-2 lg:col-span-3">
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-muted-foreground text-sm">Storage</span>
        <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-indigo-500/10 text-indigo-600 dark:text-indigo-400">
          <HardDriveIcon className="size-4" aria-hidden />
        </span>
      </div>
      <div className="font-semibold text-2xl tabular-nums leading-none">{formatBytes(total)}</div>
      <div
        className="flex h-2 overflow-hidden rounded-full bg-muted"
        role="img"
        aria-label={parts.map((p) => `${p.label} ${formatBytes(p.bytes)}`).join(", ")}
      >
        {parts.map((p) =>
          p.percent > 0 ? (
            <div
              key={p.key}
              className={STORAGE_TONES[p.key]}
              style={{ width: `${Math.max(p.percent, 1)}%` }}
              title={`${p.label}: ${formatBytes(p.bytes)}`}
            />
          ) : null,
        )}
      </div>
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-muted-foreground text-xs">
        {parts.map((p) => (
          <li key={p.key} className="flex items-center gap-1.5">
            <span className={`size-2 rounded-full ${STORAGE_TONES[p.key]}`} aria-hidden />
            {p.label} <span className="text-foreground tabular-nums">{formatBytes(p.bytes)}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** What needs attention, as a list of alerts linking to where it is fixed (v6.0.0). */
function Warnings({ warnings }: { warnings: readonly AdminWarning[] }) {
  const [dismissed, setDismissed] = useState(readDismissed);
  const visible = warnings.filter((w) => !dismissed.includes(warningKey(w)));
  if (visible.length === 0) return null;
  const dismiss = (w: AdminWarning) => {
    // Keep only keys of warnings that still exist, so the list can't grow forever.
    const live = new Set(warnings.map(warningKey));
    const next = [...dismissed.filter((k) => live.has(k)), warningKey(w)];
    setDismissed(next);
    try {
      localStorage.setItem(DISMISSED_KEY, JSON.stringify(next));
    } catch {
      // Storage full or blocked: dismissed for this page only.
    }
  };
  return (
    <section aria-label="Needs attention" className="flex flex-col gap-2">
      <ul className="flex flex-col gap-2">
        {visible.map((w) => {
          const tab = WARNING_TABS[w.code];
          const body = (
            <>
              <TriangleAlertIcon
                className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400"
                aria-hidden
              />
              <span className="flex-1">{w.message}</span>
              {tab && (
                <ChevronRightIcon className="mt-0.5 size-4 shrink-0 opacity-60" aria-hidden />
              )}
            </>
          );
          const cls =
            "flex items-start gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 py-2 pr-10 pl-3 text-sm";
          return (
            <li key={w.code} className="relative">
              {tab ? (
                <Link
                  to="/admin"
                  search={{ tab }}
                  className={`${cls} transition-colors hover:bg-amber-500/15 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring`}
                >
                  {body}
                </Link>
              ) : (
                <div className={cls}>{body}</div>
              )}
              <button
                type="button"
                onClick={() => dismiss(w)}
                aria-label="Dismiss warning"
                title="Dismiss"
                className="absolute top-1.5 right-1.5 rounded-md p-1 opacity-60 transition hover:bg-amber-500/20 hover:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                <XIcon className="size-4" aria-hidden />
              </button>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

/** localStorage key of the warnings an admin dismissed in this browser. */
const DISMISSED_KEY = "bedocu:dismissed-warnings";

/** A dismissed warning comes back when its message changes (e.g. a new count). */
function warningKey(w: AdminWarning): string {
  return `${w.code}:${w.message}`;
}

function readDismissed(): string[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(DISMISSED_KEY) ?? "[]");
    return Array.isArray(v) ? v.filter((k): k is string => typeof k === "string") : [];
  } catch {
    return [];
  }
}
