import { Link, type LinkProps } from "@tanstack/react-router";
import {
  ArchiveIcon,
  BriefcaseIcon,
  DatabaseIcon,
  FileTextIcon,
  FolderIcon,
  GlobeIcon,
  LayersIcon,
  type LucideIcon,
  PaperclipIcon,
  ShieldIcon,
  UsersIcon,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useAdminStats } from "@/lib/api/admin";
import { apiErrorMessage } from "@/lib/api/errors";
import type { AdminStats } from "@/lib/api/types";

/** The numeric counts of the stats answer. */
type CountKey = Exclude<keyof AdminStats, "database">;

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
      <div>
        <h2 className="font-semibold">Dashboard</h2>
        <p className="text-muted-foreground text-sm">Everything on this instance, at a glance.</p>
      </div>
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
