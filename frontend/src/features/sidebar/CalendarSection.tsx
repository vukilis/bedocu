// Collapsible "Calendar" section of the notes sidebar: a link to /calendar
// and, while open, a mini month calendar (lazy, loaded only when open).
import { Link } from "@tanstack/react-router";
import CalendarDaysIcon from "lucide-react/icons/calendar-days";
import ChevronRightIcon from "lucide-react/icons/chevron-right";
import ExternalLinkIcon from "lucide-react/icons/square-arrow-out-up-right";
import { lazy, Suspense, useEffect, useId, useState } from "react";
import { Button } from "@/components/ui/button";
import { loadJSON, saveJSON } from "@/lib/storage";
import { cn } from "@/lib/utils";

const OPEN_KEY = "sidebar-calendar-open";

const MiniCalendar = lazy(() =>
  import("@/features/calendar/MiniCalendar").then((m) => ({ default: m.MiniCalendar })),
);

const menuButton =
  "text-muted-foreground hover:bg-sidebar-border hover:text-sidebar-foreground dark:hover:bg-sidebar-border";

export function CalendarSection() {
  const bodyId = useId();
  const [open, setOpen] = useState(() => loadJSON(OPEN_KEY) === true);
  useEffect(() => saveJSON(OPEN_KEY, open), [open]);

  return (
    <section aria-label="Calendar" className="border-b px-2 py-2">
      <div className="flex items-center rounded-md hover:bg-sidebar-accent has-focus-visible:bg-sidebar-accent">
        <button
          type="button"
          aria-expanded={open}
          aria-controls={bodyId}
          onClick={() => setOpen((o) => !o)}
          className="flex h-(--sidebar-head) min-w-0 flex-1 items-center gap-1.5 rounded-md pl-1.5 text-left font-medium text-sm outline-none focus-visible:ring-2 focus-visible:ring-sidebar-ring"
        >
          <ChevronRightIcon
            aria-hidden="true"
            className={cn(
              "size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
              open && "rotate-90",
            )}
          />
          <CalendarDaysIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          <span className="truncate">Calendar</span>
        </button>
        <Button
          asChild
          variant="ghost"
          size="icon-xs"
          className={cn("mr-1", menuButton)}
          title="Open calendar"
        >
          <Link to="/calendar" aria-label="Open calendar">
            <ExternalLinkIcon />
          </Link>
        </Button>
      </div>
      {open && (
        <div id={bodyId}>
          <Suspense fallback={<div className="h-64" />}>
            <MiniCalendar />
          </Suspense>
        </div>
      )}
    </section>
  );
}
