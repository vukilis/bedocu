// The calendar page's Overview card (top right, next to the month): how many
// notes were created and modified in the selected day or range, my unread
// notifications then, and the most active projects and people. The Created
// and Modified tiles filter the note list; a project row sets the project
// filter (AGENTS.md v7.0.0 Calendar).
import BellIcon from "lucide-react/icons/bell";
import FilePlusIcon from "lucide-react/icons/file-plus";
import PencilIcon from "lucide-react/icons/pencil";
import type { ComponentType, SVGProps } from "react";
import { Skeleton } from "@/components/ui/skeleton";
import { useCalendarSummary } from "@/lib/api/calendar";
import { apiErrorMessage } from "@/lib/api/errors";
import type { DayRange } from "@/lib/calendar";
import { cn } from "@/lib/utils";

type Show = "created" | "modified";

export function CalendarSummary({
  range,
  heading,
  projectId,
  show,
  onShow,
  onProject,
  onNotifications,
}: {
  range: DayRange;
  heading: string;
  projectId: number;
  show: Show | undefined;
  /** undefined = every note again. */
  onShow: (show: Show | undefined) => void;
  onProject: (id: number) => void;
  /** Moves to the Notifications column. */
  onNotifications: () => void;
}) {
  const summary = useCalendarSummary(range, projectId);
  const s = summary.data;
  const maxProject = Math.max(1, ...(s?.projects.map((p) => p.count) ?? []));

  return (
    <section
      aria-labelledby="calendar-overview"
      className="flex min-w-0 flex-col gap-4 rounded-lg border p-3 md:p-4"
    >
      <h2 id="calendar-overview" className="truncate font-semibold text-lg">
        Overview <span className="font-normal text-muted-foreground text-sm">· {heading}</span>
      </h2>

      {summary.isError ? (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(summary.error, "Could not load the overview.")}
        </p>
      ) : !s ? (
        <div className="flex flex-col gap-3" role="status" aria-label="Loading">
          <div className="grid grid-cols-3 gap-2">
            <Skeleton className="h-20" />
            <Skeleton className="h-20" />
            <Skeleton className="h-20" />
          </div>
          <Skeleton className="h-24" />
        </div>
      ) : (
        <>
          <div className="grid grid-cols-3 gap-2">
            <Tile
              icon={FilePlusIcon}
              label="Created"
              value={s.created}
              pressed={show === "created"}
              onClick={() => onShow(show === "created" ? undefined : "created")}
            />
            <Tile
              icon={PencilIcon}
              label="Modified"
              value={s.modified}
              pressed={show === "modified"}
              onClick={() => onShow(show === "modified" ? undefined : "modified")}
            />
            <Tile
              icon={BellIcon}
              label="Unread"
              value={s.unread}
              alert={s.unread > 0}
              onClick={onNotifications}
            />
          </div>

          <div className="flex flex-col gap-1.5">
            <h3 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">
              Most active projects
            </h3>
            {s.projects.length === 0 ? (
              <p className="text-muted-foreground text-sm">No activity.</p>
            ) : (
              <ul className="flex flex-col gap-0.5">
                {s.projects.map((p) => (
                  <li key={p.id}>
                    <button
                      type="button"
                      onClick={() => onProject(p.id)}
                      disabled={p.id === projectId}
                      title={p.id === projectId ? undefined : `Show only ${p.name}`}
                      className="grid w-full grid-cols-[minmax(0,8rem)_1fr_auto] items-center gap-2 rounded-md px-1.5 py-1 text-left text-sm outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring disabled:hover:bg-transparent"
                    >
                      <span className="truncate">{p.name}</span>
                      <span
                        className="h-2 overflow-hidden rounded-full bg-muted"
                        aria-hidden="true"
                      >
                        <span
                          className="block h-full rounded-full bg-primary"
                          style={{ width: `${(p.count / maxProject) * 100}%` }}
                        />
                      </span>
                      <span className="text-muted-foreground text-xs tabular-nums">
                        {p.count} {p.count === 1 ? "note" : "notes"}
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>

          <div className="flex flex-col gap-1.5">
            <h3 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">
              Who worked
            </h3>
            {s.people.length === 0 ? (
              <p className="text-muted-foreground text-sm">Nobody.</p>
            ) : (
              <ul className="flex flex-wrap gap-1.5">
                {s.people.map((p) => (
                  <li
                    key={p.id}
                    className="flex items-center gap-1.5 rounded-full border py-0.5 pr-2.5 pl-0.5 text-sm"
                    title={`${p.username}: ${p.count} ${p.count === 1 ? "note" : "notes"}`}
                  >
                    <span
                      aria-hidden="true"
                      className="flex size-6 items-center justify-center rounded-full bg-primary/15 font-medium text-primary text-xs uppercase"
                    >
                      {p.username.slice(0, 1)}
                    </span>
                    <span className="max-w-32 truncate">{p.username}</span>
                    <span className="text-muted-foreground text-xs tabular-nums">{p.count}</span>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </>
      )}
    </section>
  );
}

function Tile({
  icon: Icon,
  label,
  value,
  pressed,
  alert = false,
  onClick,
}: {
  icon: ComponentType<SVGProps<SVGSVGElement>>;
  label: string;
  value: number;
  /** Set for the tiles that filter the note list. */
  pressed?: boolean;
  alert?: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      aria-pressed={pressed}
      onClick={onClick}
      className={cn(
        "flex flex-col items-start gap-1 rounded-md border p-2.5 text-left outline-none transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring",
        pressed && "border-primary bg-primary/10 hover:bg-primary/15",
      )}
    >
      <span className="flex items-center gap-1.5 text-muted-foreground text-xs">
        <Icon className={cn("size-3.5", alert && "text-destructive")} aria-hidden="true" />
        {label}
      </span>
      <span
        className={cn(
          "font-semibold text-2xl tabular-nums leading-none",
          alert && "text-destructive",
        )}
      >
        {value}
      </span>
    </button>
  );
}
