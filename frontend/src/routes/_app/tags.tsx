import { createFileRoute } from "@tanstack/react-router";
import { parseTagsSearch } from "@/features/tags/search";
import { TagsPage } from "@/features/tags/TagsPage";

// The component is code-split (autoCodeSplitting); only the search parser
// stays with the route tree.
export const Route = createFileRoute("/_app/tags")({
  validateSearch: parseTagsSearch,
  component: TagsRoute,
});

function TagsRoute() {
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  return <TagsPage search={search} onSearch={(s, replace) => navigate({ search: s, replace })} />;
}
