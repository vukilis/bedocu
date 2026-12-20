import { createFileRoute } from "@tanstack/react-router";
import { CalendarPage } from "@/features/calendar/CalendarPage";
import { parseCalendarSearch } from "@/features/calendar/search";

// The component is code-split (autoCodeSplitting); only the search parser
// stays with the route tree.
export const Route = createFileRoute("/_app/calendar")({
  validateSearch: parseCalendarSearch,
  component: CalendarRoute,
});

function CalendarRoute() {
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  return (
    <CalendarPage search={search} onSearch={(s, replace) => navigate({ search: s, replace })} />
  );
}
