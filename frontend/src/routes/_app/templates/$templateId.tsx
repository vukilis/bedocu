import { useQuery } from "@tanstack/react-query";
import { createFileRoute, notFound } from "@tanstack/react-router";
import { Skeleton } from "@/components/ui/skeleton";
import { preloadEditor } from "@/features/editor/preload";
import { TemplateEditor } from "@/features/templates/TemplateEditor";
import { apiErrorMessage } from "@/lib/api/errors";
import { templateQueryOptions } from "@/lib/api/templates";

// /templates/<id>: edit a template (read-only for users who can only use it).
function parseId(raw: string): number | null {
  const id = Number(raw);
  return Number.isSafeInteger(id) && id > 0 ? id : null;
}

export const Route = createFileRoute("/_app/templates/$templateId")({
  loader: ({ context, params }) => {
    const id = parseId(params.templateId);
    if (id === null) throw notFound();
    void context.queryClient.prefetchQuery(templateQueryOptions(id));
    preloadEditor();
  },
  component: TemplatePage,
});

function TemplatePage() {
  const { templateId } = Route.useParams();
  const id = parseId(templateId) ?? 0;
  const tpl = useQuery(templateQueryOptions(id));
  if (tpl.isPending) {
    return (
      <div className="flex flex-col gap-2 p-4">
        <Skeleton className="h-8 w-1/2" />
        <Skeleton className="h-4 w-2/3" />
      </div>
    );
  }
  if (!tpl.data) {
    return (
      <p role="alert" className="p-6 text-center text-muted-foreground text-sm">
        {apiErrorMessage(tpl.error, "Could not load the template.")}
      </p>
    );
  }
  // Remount per template, so the draft starts from its content.
  return <TemplateEditor key={tpl.data.id} template={tpl.data} />;
}
