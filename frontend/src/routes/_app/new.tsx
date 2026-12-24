import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { type ReactNode, useEffect, useRef } from "react";
import { toast } from "sonner";
import { Skeleton } from "@/components/ui/skeleton";
import { NewDocumentEditor } from "@/features/documents/DocumentEditor";
import { isDocType } from "@/features/documents/doc-types";
import { preloadEditor } from "@/features/editor/preload";
import { fillPlaceholders } from "@/features/templates/placeholders";
import { useMe } from "@/lib/api/auth";
import { collectionsQueryOptions } from "@/lib/api/collections";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import { templateQueryOptions } from "@/lib/api/templates";
import type { DocType, Template } from "@/lib/api/types";
import { type DateTimePrefs, formatDate, formatTime } from "@/lib/datetime";

interface NewSearch {
  /** Preselected project id. */
  project?: number;
  /** Preselected collection id inside ?project= (omitted: the project root). */
  collection?: number;
  /** Preselected folder inside the collection, e.g. "api/v2". */
  folder?: string;
  /** The new note's type (omitted: the new_note_type preference). */
  type?: DocType;
  /** Start from this template (its content, type and name). */
  template?: number;
}

/** What a note from a template starts with. */
interface NoteStart {
  title: string;
  content: string;
  type: DocType;
  template: { id: number; projectId: number | null };
}

export const Route = createFileRoute("/_app/new")({
  validateSearch: (search: Record<string, unknown>): NewSearch => {
    const out: NewSearch = {};
    const n = Number(search.project);
    if (Number.isInteger(n) && n > 0) out.project = n;
    const c = Number(search.collection);
    if (Number.isInteger(c) && c > 0) out.collection = c;
    if (typeof search.folder === "string" && search.folder !== "") out.folder = search.folder;
    if (isDocType(search.type)) out.type = search.type;
    const t = Number(search.template);
    if (Number.isInteger(t) && t > 0) out.template = t;
    return out;
  },
  loaderDeps: ({ search }) => ({
    project: search.project,
    collection: search.collection,
    template: search.template,
  }),
  loader: ({ context, deps }) => {
    // ?collection= is applied once the project's collections confirm it: start loading them.
    if (deps.project !== undefined && deps.collection !== undefined) {
      void context.queryClient.prefetchQuery(collectionsQueryOptions(deps.project));
    }
    if (deps.template !== undefined) {
      void context.queryClient.prefetchQuery(templateQueryOptions(deps.template));
    }
    return preloadEditor();
  },
  component: NewPage,
});

function NewPage() {
  const { project, collection, folder, type, template } = Route.useSearch();
  // Remount on any search change so the preselection applies.
  const key = `${project ?? 0}:${collection ?? 0}:${folder ?? ""}:${type ?? ""}:${template ?? 0}`;
  const prefs = usePreferences();
  // The type is only read when the editor mounts, so wait for the preference.
  if (type === undefined && prefs.isPending) return <NewSkeleton />;
  const editor = (initial?: NoteStart) => (
    <NewDocumentEditor
      key={key}
      defaultProjectId={project}
      defaultCollectionId={collection}
      defaultFolder={folder}
      defaultType={type ?? prefs.data?.new_note_type}
      initial={initial}
    />
  );
  if (template === undefined) return editor();
  return <FromTemplate id={template} editor={editor} />;
}

/**
 * /new?template=<id>: loads the template and starts the note with its
 * content and type, titled like the template. {{date}}, {{time}} and
 * {{author}} are filled right away (the user's date and time format);
 * {{title}} and {{project}} when the note is created, since the title and
 * the project can still change until then. A template that can't be
 * loaded falls back to an empty note.
 */
function FromTemplate({ id, editor }: { id: number; editor: (initial?: NoteStart) => ReactNode }) {
  const tpl = useQuery(templateQueryOptions(id));
  const prefs = usePreferences();
  const me = useMe().data;
  // Filled once: a refetch (window focus) or a later minute must not reset the draft.
  const frozen = useRef<NoteStart | undefined>(undefined);
  if (!frozen.current && tpl.data && !prefs.isPending && me !== undefined) {
    frozen.current = fromTemplate(tpl.data, prefs.data, me ? me.display_name || me.username : "");
  }
  const initial = frozen.current;
  const failed = tpl.isError && !initial;
  useEffect(() => {
    if (failed) toast.error(apiErrorMessage(tpl.error, "Could not load the template."));
  }, [failed, tpl.error]);
  if (failed) return editor();
  if (!initial) {
    return <NewSkeleton />;
  }
  return editor(initial);
}

function NewSkeleton() {
  return (
    <div className="flex flex-col gap-2 p-4">
      <Skeleton className="h-8 w-1/2" />
      <Skeleton className="h-4 w-2/3" />
      <Skeleton className="h-4 w-1/2" />
    </div>
  );
}

function fromTemplate(t: Template, prefs: DateTimePrefs | undefined, author: string): NoteStart {
  const now = Date.now();
  return {
    title: t.name,
    type: t.type,
    template: { id: t.id, projectId: t.project_id },
    content: fillPlaceholders(t.content ?? "", {
      date: formatDate(now, prefs?.date_format ?? "DD.MM.YYYY"),
      time: formatTime(now, prefs?.time_format ?? "24h"),
      author,
    }),
  };
}
