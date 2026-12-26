import { type HistoryState, Link, useNavigate, useRouterState } from "@tanstack/react-router";
import { HistoryIcon, LockIcon, PencilIcon, TriangleAlertIcon, XIcon } from "lucide-react";
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { buttonVariants } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { DEFAULT_SYNTAX_THEME } from "@/features/editor/highlight";
import { loadPreview, preloadEditor } from "@/features/editor/preload";
import { VersionHistory } from "@/features/editor/VersionHistory";
import { useEmbeds } from "@/features/embeds/use-embeds";
import { PresentBanner } from "@/features/present/PresentBanner";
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
import type { Document, NoteWidth } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";
import { ariaCombo, formatCombo } from "@/lib/shortcuts";
import { useShortcut, useShortcuts } from "@/lib/use-shortcuts";
import { cn } from "@/lib/utils";
import { BacklinksButton } from "./Backlinks";
import { DocTypeBadge } from "./DocTypeBadge";
import { ArchiveButton, IconButton } from "./DocumentActions";
import { DocumentBreadcrumb } from "./DocumentBreadcrumb";
import { DocumentMenu } from "./DocumentMenu";
import { DocumentStats } from "./DocumentStats";
import { ExportMenu } from "./ExportMenu";
import { LastModified } from "./LastModified";
import { documentLink } from "./links";
import { useNoteRefs } from "./note-refs";
import { NOTE_WIDTH_CLASS, noteFont, noteWidth } from "./reading";
import { ShareMenu } from "./ShareMenu";
import { useSplitMenu } from "./SplitPicker";
import { SubscribeButton } from "./SubscribeButton";
import {
  type DocumentSearch,
  type PresentParam,
  parseDocumentSearch,
  withEdit,
  withPresent,
} from "./split";
import { useSplitNavigate, useSplitState } from "./split-nav";
import { useSplitPane } from "./split-pane";
import { TocButton, TocColumn, useToc } from "./TableOfContents";
import { taskProgress } from "./tasks";
import { tocPosition } from "./toc";
import { useLinkPreview } from "./use-link-preview";
import { useTaskToggle } from "./use-task-toggle";
import { useUserCard } from "./use-user-card";
import { OnlineViewers, ViewerInsightsButton } from "./ViewerInsights";

const Preview = lazy(loadPreview);
const PresentOverlay = lazy(() => import("@/features/present/PresentOverlay"));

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

function ContentSkeleton({ width }: { width: NoteWidth }) {
  return (
    <div className={cn("mx-auto flex w-full flex-col gap-3 px-6 py-4", NOTE_WIDTH_CLASS[width])}>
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
 * Present mode of the read view: `?present=1|follow` for the route's note
 * (so a follow link opens it), local state in the right pane of split view.
 */
function usePresentMode(rightPane: boolean) {
  const navigate = useNavigate();
  const fromUrl = useRouterState({
    select: (s) => parseDocumentSearch(s.location.search as Record<string, unknown>).present,
  });
  const [local, setLocal] = useState<PresentParam | null>(null);
  const mode = rightPane ? local : (fromUrl ?? null);
  const set = useCallback(
    (p: PresentParam | null) => {
      if (rightPane) {
        setLocal(p);
        return;
      }
      void navigate({
        to: ".",
        search: (prev: Record<string, unknown>) => withPresent(parseDocumentSearch(prev), p),
        state: (s) => s,
        hash: true,
        replace: true,
        resetScroll: false,
      });
    },
    [rightPane, navigate],
  );
  return [mode, set] as const;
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
  const width = noteWidth(prefs?.note_width);
  const insights = prefs?.viewer_insights === true;
  useRecordView(doc.id, insights);
  // The "last opened note" start view (per browser).
  // Split view: the right pane is a second note beside the route's one; it
  // leaves the page title, the edit shortcut and the URL hash to the left.
  const splitPane = useSplitPane();
  const rightPane = splitPane?.side === "right";
  const split = useSplitMenu(doc.id);
  useEffect(() => {
    if (!rightPane) rememberLastNote(doc.id);
  }, [doc.id, rightPane]);
  const [present, setPresent] = usePresentMode(rightPane);
  // Other readers and public-link guests right now (writers only; the server decides).
  const presence = usePresence(doc.id, insights);

  const editKey = useShortcuts().edit;
  // Split view: the shortcut edits the selected pane's note (both panes
  // listen; only the selected one is enabled).
  const splitState = useSplitState();
  const splitNav = useSplitNavigate();
  useEditShortcut(
    editKey,
    canWrite && (!splitPane || splitState?.pane === splitPane.side),
    splitPane ? () => splitNav.edit(splitPane.side) : onEdit,
  );
  // Who is editing the note (writers only: it tells them Edit would be read-only).
  const lock = useDocumentLock(doc.id, canWrite).data;
  const me = useMe().data;
  // Archiving a note someone else is editing is refused (423), so hide it.
  const editor = useOtherEditor(lock?.user);
  const refs = useNoteRefs(doc.project_id, doc.dir);
  const emojis = useEmojiMap();
  const embeds = useEmbeds();
  useMarkNoteNotificationsRead(doc.id);
  // The body as state: it mounts only once the note has content.
  const [bodyEl, setBodyEl] = useState<HTMLDivElement | null>(null);
  const linkPreview = useLinkPreview(bodyEl);
  const userCard = useUserCard(bodyEl, doc.project_id, presence.users);
  const tocSide = tocPosition(prefs?.toc_position);
  const toc = useToc(bodyEl, doc.id, { enabled: tocSide !== "off", hash: !rightPane });
  const tasks = useTaskToggle(doc);
  const progress = useMemo(
    () => (doc.type === "todo" ? taskProgress(doc.content) : null),
    [doc.type, doc.content],
  );

  const lockLabel = lock
    ? lock.user.id === me?.id
      ? "You are editing in another tab"
      : `${lock.user.username} is editing`
    : "";

  return (
    <>
      {!rightPane && <PageTitle>{doc.title || "Untitled"}</PageTitle>}
      <div className="flex h-full min-h-0 flex-col bg-background">
        {/* Sized by its own width, not the viewport's (the sidebar may take part of it):
            narrow, the location and title get full rows and the options a bar below;
            from 56rem one row, options on the right. */}
        <div className="@container border-b">
          <div className="flex flex-col gap-1.5 px-3 py-2 md:px-4 @4xl:flex-row @4xl:items-center @4xl:gap-3">
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
              <DocumentBreadcrumb doc={doc} />
              <div className="flex min-w-0 items-start gap-2">
                <DocTypeBadge type={doc.type} className="mt-1 hidden @4xl:inline-flex" />
                <h1 className="line-clamp-3 min-w-0 break-words font-semibold text-lg leading-7 @4xl:line-clamp-2">
                  {doc.title || "Untitled"}
                </h1>
                {progress && progress.total > 0 && (
                  <span
                    className="mt-1.5 shrink-0 text-muted-foreground text-xs tabular-nums"
                    title={`${progress.done} of ${progress.total} tasks done`}
                  >
                    {progress.done}/{progress.total} done
                  </span>
                )}
              </div>
            </div>
            {/* Wraps instead of pushing ⋮ off screen when even the icons don't fit. */}
            <div className="-mx-1 flex min-w-0 flex-wrap items-center justify-end gap-1 @4xl:mx-0 @4xl:shrink-0 @4xl:flex-nowrap">
              {/* Narrow: the type starts the options bar, so the title keeps the whole row. */}
              {/* Narrow: icon only, so Share, Export and ⋮ stay on screen. */}
              <DocTypeBadge
                type={doc.type}
                className="ml-1 @4xl:hidden"
                labelClassName="sr-only @2xl:not-sr-only"
              />
              {lock && (
                <span
                  className="ml-1 flex min-w-0 items-center gap-1 text-muted-foreground text-xs"
                  title={`${lockLabel} · since ${formatDateTime(lock.since, prefs)}`}
                >
                  <LockIcon className="size-3.5 shrink-0 text-amber-600" aria-hidden="true" />
                  <span className="truncate">{lockLabel}</span>
                </span>
              )}
              {/* Narrow: the info above sits left, the options right. */}
              <span className="min-w-2 flex-1 @4xl:hidden" />
              {/* Large screens only (lg+); smaller ones show who is reading now in
                  the Viewers panel. */}
              <OnlineViewers
                users={presence.users}
                guests={presence.guests}
                className="hidden lg:flex"
              />
              {/* Below lg the column is hidden: the same list in a popover. */}
              {/* A half-width split pane has no room for the column: the popover always. */}
              <TocButton toc={toc} className={splitPane ? undefined : "lg:hidden"} />
              {canWrite && project && (
                <Link
                  {...(splitPane
                    ? // Split view stays in the URL, so Done comes back to it.
                      {
                        to: "/docs/$",
                        params: (p: { _splat?: string }) => p,
                        search: (prev: DocumentSearch) => withEdit(prev, splitPane.side),
                        state: (st: HistoryState) => st,
                      }
                    : documentLink(doc, project.slug, true))}
                  replace
                  className={cn(buttonVariants({ size: "sm" }), "px-2 @2xl:px-3")}
                  title={editKey ? `Edit (${formatCombo(editKey)})` : "Edit"}
                  aria-keyshortcuts={ariaCombo(editKey)}
                  onPointerEnter={preloadEditor}
                  onFocus={preloadEditor}
                >
                  <PencilIcon />
                  <span className="sr-only @2xl:not-sr-only">Edit</span>
                </Link>
              )}
              {/* Phones: only Share, Viewers and Export stay outside the ⋮ menu. */}
              <span className="hidden md:contents">
                <BacklinksButton docId={doc.id} />
                <SubscribeButton docId={doc.id} />
              </span>
              <ShareMenu doc={doc} canWrite={canWrite} />
              {canWrite && insights && (
                <ViewerInsightsButton docId={doc.id} prefs={prefs} guests={presence.guests} />
              )}
              <ExportMenu note={doc} />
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
                splitView={split}
                onPresent={() => setPresent("1")}
              />
              {splitPane && (
                <IconButton label="Close this pane" onClick={splitPane.close}>
                  <XIcon />
                </IconButton>
              )}
            </div>
          </div>
        </div>
        {present === null && <PresentBanner docId={doc.id} onFollow={() => setPresent("watch")} />}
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
          <div ref={setBodyEl} className="flex min-h-0 flex-1">
            <Suspense fallback={<ContentSkeleton width={width} />}>
              <Preview
                className="min-h-0 min-w-0 flex-1"
                source={doc.content}
                projectId={doc.project_id}
                dir={doc.dir}
                noteDir={refs.dir}
                mentions={refs.mentions}
                mentionCards
                me={refs.me}
                docType={doc.type}
                emojis={emojis}
                embeds={embeds}
                syntaxTheme={syntaxTheme}
                fontSize={fontSize}
                font={noteFont(prefs?.note_font)}
                width={width}
                delay={0}
                onTaskToggle={canWrite ? tasks.toggle : undefined}
                tasksBusy={tasks.busy}
              />
            </Suspense>
            {tocSide !== "off" && !splitPane && <TocColumn toc={toc} side={tocSide} />}
            {linkPreview}
            {userCard}
          </div>
        )}
        <div className="flex min-h-8 items-center gap-x-3 border-t px-3 py-1 text-muted-foreground text-xs md:px-4">
          <LastModified
            at={doc.updated_at}
            by={doc.updated_by?.username}
            prefs={prefs}
            externalAt={doc.external_edit_at}
          />
          <DocumentStats content={doc.content} className="ml-auto" />
        </div>
      </div>
      {present !== null && (
        <Suspense fallback={null}>
          <PresentOverlay
            doc={doc}
            mode={present === "watch" ? "watch" : "present"}
            onClose={() => setPresent(null)}
          />
        </Suspense>
      )}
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
        dark={resolvedTheme === "dark"}
        // The restore mutation puts the restored note into the query cache.
        onRestored={() => {}}
      />
    </>
  );
}
