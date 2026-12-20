import { Link } from "@tanstack/react-router";
import { HistoryIcon, LockIcon, PencilIcon, TriangleAlertIcon } from "lucide-react";
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { buttonVariants } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { DEFAULT_SYNTAX_THEME } from "@/features/editor/highlight";
import { loadPreview, preloadEditor } from "@/features/editor/preload";
import { VersionHistory } from "@/features/editor/VersionHistory";
import { rememberLastNote } from "@/features/start-view/start-view";
import { useTheme } from "@/features/theme/theme-provider";
import { PageTitle } from "@/features/topnav/slot";
import { useMe } from "@/lib/api/auth";
import { useEmojiMap } from "@/lib/api/emojis";
import { usePresence, useRecordView } from "@/lib/api/insights";
import { useDocumentLock, useOtherEditor } from "@/lib/api/locks";
import { usePreferences } from "@/lib/api/preferences";
import { useProjects } from "@/lib/api/projects";
import { useMarkNotificationsRead, useUnreadNotifications } from "@/lib/api/refs";
import type { Document } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";
import { ariaCombo, formatCombo } from "@/lib/shortcuts";
import { useShortcut, useShortcuts } from "@/lib/use-shortcuts";
import { BacklinksButton } from "./Backlinks";
import { DocTypeBadge } from "./DocTypeBadge";
import { ArchiveButton, IconButton } from "./DocumentActions";
import { DocumentBreadcrumb } from "./DocumentBreadcrumb";
import { DocumentMenu } from "./DocumentMenu";
import { DocumentStats } from "./DocumentStats";
import { LastModified } from "./LastModified";
import { documentLink } from "./links";
import { useNoteRefs } from "./note-refs";
import { ShareMenu } from "./ShareMenu";
import { SubscribeButton } from "./SubscribeButton";
import { TocButton, TocColumn, useToc } from "./TableOfContents";
import { taskProgress } from "./tasks";
import { tocPosition } from "./toc";
import { useLinkPreview } from "./use-link-preview";
import { useTaskToggle } from "./use-task-toggle";
import { OnlineViewers, ViewerInsightsButton } from "./ViewerInsights";

const Preview = lazy(loadPreview);

/** True when the key event comes from a text field, where "e" is just a letter. */
function isTyping(e: KeyboardEvent) {
  const t = e.target;
  return (
    t instanceof HTMLElement &&
    (t.isContentEditable || t.closest("input, textarea, select, [role=textbox]") !== null)
  );
}

/** Opens the editor on the edit shortcut ("E"; not while typing or with a dialog open). */
function useEditShortcut(combo: string, enabled: boolean, onEdit: () => void) {
  useShortcut(
    combo,
    (e) => {
      if (isTyping(e) || document.querySelector("[role=dialog], [role=alertdialog]")) return;
      e.preventDefault();
      onEdit();
    },
    { enabled },
  );
}

function ContentSkeleton() {
  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-3 px-6 py-4">
      <Skeleton className="h-6 w-1/2" />
      <Skeleton className="h-4 w-full" />
      <Skeleton className="h-4 w-5/6" />
      <Skeleton className="h-4 w-2/3" />
    </div>
  );
}

/** Opening a note marks my notifications about it read (once per note). */
function useMarkNoteNotificationsRead(docId: number) {
  const unread = (useUnreadNotifications().data?.unread ?? 0) > 0;
  const { mutate } = useMarkNotificationsRead();
  const done = useRef<number | null>(null);
  useEffect(() => {
    if (!unread || done.current === docId) return;
    done.current = docId;
    mutate({ document_id: docId });
  }, [docId, unread, mutate]);
}

/**
 * /docs/<path>: the default, read-only view of a note: rendered Markdown, no Monaco.
 * "Edit" (or E) opens /docs/<path>?edit=true for users who can write the project.
 */
export function DocumentView({ doc, onEdit }: { doc: Document; onEdit: () => void }) {
  const projects = useProjects();
  const prefs = usePreferences().data;
  const { resolvedTheme } = useTheme();
  const [historyOpen, setHistoryOpen] = useState(false);

  const project = projects.data?.find((c) => c.id === doc.project_id);
  // Effective access at the note's location; Templatize needs it and write at
  // the project root (project templates).
  const canWrite = doc.can_write;
  const canTemplatize = canWrite && (project?.can_write ?? false);
  const syntaxTheme = prefs?.syntax_theme ?? DEFAULT_SYNTAX_THEME;
  const fontSize = prefs?.note_text_size ?? 16;
  const insights = prefs?.viewer_insights === true;
  useRecordView(doc.id, insights);
  // The "last opened note" start view (per browser).
  useEffect(() => rememberLastNote(doc.id), [doc.id]);
  // Other readers right now (shown to writers only; the server decides).
  const online = usePresence(doc.id, insights);

  const editKey = useShortcuts().edit;
  useEditShortcut(editKey, canWrite, onEdit);
  // Who is editing the note (writers only: it tells them Edit would be read-only).
  const lock = useDocumentLock(doc.id, canWrite).data;
  const me = useMe().data;
  // Archiving a note someone else is editing is refused (423), so hide it.
  const editor = useOtherEditor(lock?.user);
  const refs = useNoteRefs(doc.project_id, doc.dir);
  const emojis = useEmojiMap();
  useMarkNoteNotificationsRead(doc.id);
  const body = useRef<HTMLDivElement | null>(null);
  // The body as state too: it mounts only once the note has content.
  const [bodyEl, setBodyEl] = useState<HTMLDivElement | null>(null);
  const bodyRef = useCallback((el: HTMLDivElement | null) => {
    body.current = el;
    setBodyEl(el);
  }, []);
  const linkPreview = useLinkPreview(body);
  const tocSide = tocPosition(prefs?.toc_position);
  const toc = useToc(bodyEl, doc.id, { enabled: tocSide !== "off", hash: true });
  const tasks = useTaskToggle(doc);
  const progress = useMemo(
    () => (doc.type === "todo" ? taskProgress(doc.content) : null),
    [doc.type, doc.content],
  );

  return (
    <>
      <PageTitle>{doc.title || "Untitled"}</PageTitle>
      <div className="flex h-full min-h-0 flex-col bg-background">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2 border-b px-3 py-2 md:px-4">
          <div className="flex min-w-0 flex-1 flex-col">
            <DocumentBreadcrumb doc={doc} />
            <div className="flex min-w-0 items-center gap-2">
              <DocTypeBadge type={doc.type} />
              <h1 className="truncate font-semibold text-lg leading-7">
                {doc.title || "Untitled"}
              </h1>
              {progress && progress.total > 0 && (
                <span
                  className="shrink-0 text-muted-foreground text-xs tabular-nums"
                  title={`${progress.done} of ${progress.total} tasks done`}
                >
                  {progress.done}/{progress.total} done
                </span>
              )}
            </div>
          </div>
          <div className="flex items-center gap-1">
            {lock && (
              <span
                className="mr-1 flex items-center gap-1 text-muted-foreground text-xs"
                title={`Editing since ${formatDateTime(lock.since, prefs)}`}
              >
                <LockIcon className="size-3.5 text-amber-600" aria-hidden="true" />
                <span className="sr-only sm:not-sr-only">
                  {lock.user.id === me?.id
                    ? "You are editing in another tab"
                    : `${lock.user.username} is editing`}
                </span>
              </span>
            )}
            <OnlineViewers users={online} />
            {/* Below lg the column is hidden: the same list in a popover. */}
            <TocButton toc={toc} className="lg:hidden" />
            {canWrite && project && (
              <Link
                {...documentLink(doc, project.slug, true)}
                replace
                className={buttonVariants({ size: "sm" })}
                title={editKey ? `Edit (${formatCombo(editKey)})` : "Edit"}
                aria-keyshortcuts={ariaCombo(editKey)}
                onPointerEnter={preloadEditor}
                onFocus={preloadEditor}
              >
                <PencilIcon />
                Edit
              </Link>
            )}
            {/* Phones: only Share and Viewers stay outside the ⋮ menu. */}
            <span className="hidden md:contents">
              <BacklinksButton docId={doc.id} />
              <SubscribeButton docId={doc.id} />
            </span>
            <ShareMenu doc={doc} canWrite={canWrite} />
            {canWrite && insights && <ViewerInsightsButton docId={doc.id} prefs={prefs} />}
            <span className="hidden md:contents">
              <IconButton label="Version history" onClick={() => setHistoryOpen(true)}>
                <HistoryIcon />
              </IconButton>
              {canWrite && !editor && <ArchiveButton doc={doc} />}
            </span>
            <DocumentMenu
              doc={doc}
              onHistory={() => setHistoryOpen(true)}
              canArchive={canWrite && !editor}
              canTemplatize={canTemplatize}
              backlinks
            />
          </div>
        </div>
        {doc.missing && (
          <p role="alert" className="flex items-center gap-2 border-b px-3 py-2 text-sm md:px-4">
            <TriangleAlertIcon className="size-4 shrink-0 text-amber-500" />
            The file of this note is missing on disk.
            {canWrite && " Open the editor and save to write it again."}
          </p>
        )}
        {doc.content.trim() === "" && !doc.missing ? (
          <div className="flex flex-1 flex-col items-center justify-center gap-2 px-6 text-center text-muted-foreground text-sm">
            <p>This note is empty.</p>
            {canWrite && project && (
              <Link
                {...documentLink(doc, project.slug, true)}
                replace
                className="underline underline-offset-4"
              >
                Start writing
              </Link>
            )}
          </div>
        ) : (
          <div ref={bodyRef} className="flex min-h-0 flex-1">
            <Suspense fallback={<ContentSkeleton />}>
              <Preview
                className="min-h-0 min-w-0 flex-1"
                source={doc.content}
                projectId={doc.project_id}
                dir={doc.dir}
                noteDir={refs.dir}
                mentions={refs.mentions}
                me={refs.me}
                docType={doc.type}
                emojis={emojis}
                syntaxTheme={syntaxTheme}
                fontSize={fontSize}
                delay={0}
                onTaskToggle={canWrite ? tasks.toggle : undefined}
                tasksBusy={tasks.busy}
              />
            </Suspense>
            {tocSide !== "off" && <TocColumn toc={toc} side={tocSide} />}
            {linkPreview}
          </div>
        )}
        <div className="flex min-h-8 items-center gap-x-3 border-t px-3 py-1 text-muted-foreground text-xs md:px-4">
          <LastModified at={doc.updated_at} by={doc.updated_by?.username} prefs={prefs} />
          <DocumentStats content={doc.content} className="ml-auto" />
        </div>
      </div>
      <VersionHistory
        open={historyOpen}
        onOpenChange={setHistoryOpen}
        doc={doc}
        baseVersion={doc.version}
        current={doc.content}
        dirty={false}
        readOnly={!canWrite}
        prefs={prefs}
        syntaxTheme={syntaxTheme}
        fontSize={fontSize}
        dark={resolvedTheme === "dark"}
        // The restore mutation puts the restored note into the query cache.
        onRestored={() => {}}
      />
    </>
  );
}
