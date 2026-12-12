import { createFileRoute } from "@tanstack/react-router";
import { preloadEditor } from "@/features/editor/preload";
import { TemplateEditor } from "@/features/templates/TemplateEditor";

interface NewTemplateSearch {
  /** Preselected project (omitted: workspace for admins, else the first writable project). */
  project?: number;
}

// /templates/new[?project=]: a new, empty template.
export const Route = createFileRoute("/_app/templates/new")({
  validateSearch: (search: Record<string, unknown>): NewTemplateSearch => {
    const n = Number(search.project);
    return Number.isInteger(n) && n > 0 ? { project: n } : {};
  },
  loader: () => preloadEditor(),
  component: NewTemplatePage,
});

function NewTemplatePage() {
  const { project } = Route.useSearch();
  return <TemplateEditor key={project ?? 0} defaultProjectId={project} />;
}
