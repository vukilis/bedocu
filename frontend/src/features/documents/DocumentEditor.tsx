import { useQueryClient } from "@tanstack/react-query";
import { useCanGoBack, useNavigate, useRouter, useRouterState } from "@tanstack/react-router";
import {
  ArchiveIcon,
  BookOpenIcon,
  ColumnsIcon,
  EllipsisVerticalIcon,
  EyeIcon,
  FileDownIcon,
  HistoryIcon,
  LinkIcon,
  Maximize2Icon,
  Minimize2Icon,
  PencilIcon,
  SaveIcon,
  Share2Icon,
  SlidersHorizontalIcon,
  TriangleAlertIcon,
  XIcon,
} from "lucide-react";
import {
  lazy,
  type ReactNode,
  Suspense,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { toast } from "sonner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import type { FormatAction } from "@/features/editor/format";
import { DEFAULT_SYNTAX_THEME } from "@/features/editor/highlight";
import {
  noteDir,
  rebaseAttachmentLinks,
  rebaseNoteLinks,
  relativeFromDir,
  uploadMarkdown,
} from "@/features/editor/links";
import type { EditorHandle } from "@/features/editor/MarkdownEditor";
import { loadMarkdownEditor, loadPreview } from "@/features/editor/preload";
import { SelectionCount, useSelectionStore } from "@/features/editor/SelectionCount";
import type { ScrollPos } from "@/features/editor/scroll-sync";
import { Toolbar } from "@/features/editor/Toolbar";
import { VersionHistory } from "@/features/editor/VersionHistory";
import { useViewState } from "@/features/editor/view-state";
import { useEmbeds } from "@/features/embeds/use-embeds";
import {
  fillPlaceholders,
  notePlaceholders,
  type PlaceholderValues,
} from "@/features/templates/placeholders";
import { useTheme } from "@/features/theme/theme-provider";
import { PageTitle } from "@/features/topnav/slot";
import { uploadAttachment } from "@/lib/api/attachments";
import { useCollections } from "@/lib/api/collections";
import { useClientConfig } from "@/lib/api/config";
import {
  conflictCurrent,
  contentBlockedMessage,
  useCreateDocument,
  useUpdateDocument,
} from "@/lib/api/documents";
import { emojiMap, useEmojis } from "@/lib/api/emojis";
import { apiErrorMessage } from "@/lib/api/errors";
import { queryKeys } from "@/lib/api/keys";
import { lockHolder } from "@/lib/api/locks";
import { usePreferences } from "@/lib/api/preferences";
import { useProjects, writableProjects } from "@/lib/api/projects";
import { tagsQueryOptions } from "@/lib/api/tags";
import type { DocType, Document, Project } from "@/lib/api/types";
import { documentPath, locationDir } from "@/lib/doc-path";
import { useLiveEditing } from "@/lib/live";
import { DESKTOP_QUERY, useMediaQuery } from "@/lib/use-media-query";
import { useShortcut, useShortcuts } from "@/lib/use-shortcuts";
import { cn } from "@/lib/utils";
import { ConflictDialog } from "./ConflictDialog";
import { DocTypeSelect } from "./DocTypeSelect";
import { ArchiveButton, IconButton } from "./DocumentActions";
import { DocumentBreadcrumb } from "./DocumentBreadcrumb";
import { DocumentMenu } from "./DocumentMenu";
import { DocumentStats } from "./DocumentStats";
import { DEFAULT_DOC_TYPE, isStarterOrEmpty, starterContent } from "./doc-types";
import { ExportMenu } from "./ExportMenu";
import { useEditLock } from "./edit-lock";
import { LastModified } from "./LastModified";
import { LeaveGuard } from "./LeaveGuard";
import { LocationPicker, type LocationPickerClasses } from "./LocationPicker";
import { LockBanner } from "./LockBanner";
import { documentLink } from "./links";
import { useNoteRefs } from "./note-refs";
import { editorTextSize, noteFont } from "./reading";
import { ShareMenu } from "./ShareMenu";
import { type DocumentSearch, withoutEdit } from "./split";
import { TocButton, useToc } from "./TableOfContents";
import { tocPosition } from "./toc";
import { useLinkPreview } from "./use-link-preview";
import { useUserCard } from "./use-user-card";

// Monaco and the preview (markdown-it, DOMPurify, shiki) live in their own chunks.
const MarkdownEditor = lazy(loadMarkdownEditor);
const Preview = lazy(loadPreview);

const DEFAULT_AUTOSAVE_MS = 1000;
// Editor header fields (location and type), sized by the header's own width
// (@container): labelled rows while it is narrow (phones), one compact row
// from 36rem up.
const fieldRow = "flex w-full items-center gap-2 @xl:contents";
const fieldLabel = "w-18 shrink-0 text-muted-foreground text-sm @xl:sr-only";
const headerFields: LocationPickerClasses = {
  field: fieldRow,
  label: cn(fieldLabel, "font-normal"),
  project: "min-w-0 flex-1 @xl:w-44 @xl:flex-none",
  collection: "min-w-0 flex-1 @xl:w-40 @xl:flex-none",
  folder: "min-w-0 flex-1 @xl:w-36 @xl:flex-none",
};

interface Draft {
  title: string;
  projectId: number | null;
  /** null = the project root. */
  collectionId: number | null;
  /**
   * Folder inside the collection as typed; the server slugifies it
   * ("API docs/v2" → "api-docs/v2"). Needs a collection.
   */
  folder: string;
  content: string;
  type: DocType;
}

/** Where a note's relative links are written for: project + dir ([<collection>/][<folder>]). */
interface LinkBase {
  projectId: number | null;
  dir: string;
  /**
   * The notes/-relative dir the content's note links are written from, when
   * not the project's dir: "_templates" for a note from a workspace template
   * (the server rebases them on create).
   */
  noteDir?: string;
}

/** Where workspace templates live, relative to notes/. */
const WORKSPACE_TEMPLATES_DIR = "_templates";

function draftOf(d: Document): Draft {
  return {
    title: d.title,
    projectId: d.project_id,
    collectionId: d.collection_id,
    folder: d.folder,
    content: d.content,
    type: d.type ?? DEFAULT_DOC_TYPE,
  };
}

/** The editor's base: the saved note's version, its draft and its dir (from the server). */
interface Base {
  version: number;
  draft: Draft;
  dir: string;
}

function baseOf(d: Document): Base {
  return { version: d.version, draft: draftOf(d), dir: d.dir };
}

function sameDraft(a: Draft, b: Draft) {
  return (
    a.title === b.title &&
    a.projectId === b.projectId &&
    a.collectionId === b.collectionId &&
    a.folder === b.folder &&
    a.content === b.content &&
    a.type === b.type
  );
}

/** Editor-related preferences with safe defaults while they load. */
function useEditorPrefs() {
  const prefs = usePreferences().data;
  const { resolvedTheme } = useTheme();
  return {
    prefs,
    fontSize: prefs?.note_text_size ?? 16,
    font: noteFont(prefs?.note_font),
    editorFontSize: editorTextSize(prefs),
    lineNumbers: prefs?.editor_line_numbers ?? false,
    wordWrap: prefs?.editor_word_wrap ?? true,
    syntaxTheme: prefs?.syntax_theme ?? DEFAULT_SYNTAX_THEME,
    autosave: prefs?.autosave ?? true,
    dark: resolvedTheme === "dark",
  };
}

/**
 * Calls the latest onSave on the save shortcut (Ctrl/Cmd+S) anywhere on the page. Monaco handles
 * the shortcut itself while focused (and marks the event handled), so this
 * skips already-handled events to save only once.
 */
function useSaveShortcut(onSave: () => void) {
  useShortcut(
    useShortcuts().save,
    (e) => {
      e.preventDefault();
      onSave();
    },
    { repeat: true },
  );
}

/** Asks before leaving the page (reload, close tab) with unsaved changes. */
function useWarnOnUnload(dirty: boolean) {
  useEffect(() => {
    if (!dirty) return;
    function onBeforeUnload(e: BeforeUnloadEvent) {
      e.preventDefault();
    }
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [dirty]);
}

/** Uploads a pasted, dropped or picked file into the project of `at` and returns its relative Markdown link. */
function useUploader(
  at: LinkBase,
  documentId: number | undefined,
  maxUploadMB: number | undefined,
) {
  const ref = useRef({ at, documentId, maxUploadMB });
  ref.current = { at, documentId, maxUploadMB };
  return async (file: File): Promise<string | null> => {
    const { at: d, documentId: docId, maxUploadMB: max } = ref.current;
    if (d.projectId === null) {
      toast.error("Choose a project before adding files.");
      return null;
    }
    if (max && file.size > max * 1024 * 1024) {
      toast.error(`${file.name} is larger than ${max} MB.`);
      return null;
    }
    try {
      const a = await uploadAttachment(d.projectId, file, docId);
      return uploadMarkdown(a.name, a.mime_type, relativeFromDir(d.dir, a.path));
    } catch (err) {
      toast.error(apiErrorMessage(err, `Could not upload ${file.name}.`));
      return null;
    }
  };
}

/**
 * Where the content's relative links point: `base` (the saved location) if
 * given, else the draft's location, whose dir needs the collection's slug.
 */
function useLinkBase(draft: Draft, base?: LinkBase): LinkBase {
  const collections = useCollections(draft.projectId, {
    enabled: base === undefined && draft.collectionId !== null,
  }).data;
  if (base) return base;
  const slug = collections?.find((c) => c.id === draft.collectionId)?.slug;
  return { projectId: draft.projectId, dir: locationDir(slug, draft.folder) };
}

function EditorSkeleton() {
  return (
    <div className="flex flex-col gap-2 p-4">
      <Skeleton className="h-4 w-2/3" />
      <Skeleton className="h-4 w-1/2" />
      <Skeleton className="h-4 w-3/5" />
    </div>
  );
}

interface ShellProps {
  draft: Draft;
  onChange: (d: Draft) => void;
  readOnly?: boolean;
  /** Buttons on the right of the header row. */
  actions?: ReactNode;
  banner?: ReactNode;
  /** The saved note's breadcrumb (absent for a new one). */
  breadcrumb?: ReactNode;
  footer?: ReactNode;
  uploadFile: (file: File) => Promise<string | null>;
  onSave: () => void;
  /** Esc (outside fullscreen, dialogs and editor widgets) calls this. */
  onClose?: () => void;
  /**
   * Where the content's relative attachment links point (the saved location).
   * Defaults to the draft's; differs while a move to another folder or
   * project is not saved yet (the server rebases the links on save).
   */
  linkBase?: LinkBase;
  /** The saved note (absent for a new one): left out of the "@" note suggestions. */
  docId?: number;
  /**
   * Placeholders shown filled in the preview only (a new note from a
   * template: {{title}} and {{project}} are filled in the text on create).
   */
  previewValues?: PlaceholderValues;
}

/** Title / project / collection / folder header, toolbar, Monaco + preview, footer. */
function EditorShell({
  draft,
  onChange,
  readOnly,
  actions,
  banner,
  breadcrumb,
  footer,
  uploadFile,
  onSave,
  onClose,
  linkBase,
  docId,
  previewValues,
}: ShellProps) {
  const titleId = useId();
  const typeLabelId = useId();
  const detailsId = useId();
  // Phones: location and type fold away behind a button next to the title;
  // open from the start for a new note, which has no breadcrumb to show where it goes.
  const [detailsOpen, setDetailsOpen] = useState(!breadcrumb);
  const ep = useEditorPrefs();
  const view = useViewState(onClose);
  const wide = useMediaQuery(DESKTOP_QUERY);
  const handle = useRef<EditorHandle | null>(null);
  const selection = useSelectionStore();
  const previewScroll = useRef<((pos: ScrollPos) => void) | null>(null);
  // Latest draft for the editor's onChange (Monaco calls it outside React's render).
  const draftRef = useRef(draft);
  draftRef.current = draft;
  // "On this page" of the live preview (a popover: the split view has no room for a column).
  const [panesEl, setPanesEl] = useState<HTMLDivElement | null>(null);
  // Hover cards for note links in the preview (mentioned users: userCard below).
  const linkPreview = useLinkPreview(panesEl);
  const toc = useToc(panesEl, docId ?? 0, {
    enabled: tocPosition(ep.prefs?.toc_position) !== "off",
  });

  const showPreview = view.preview;
  const showEditor = !showPreview || wide;
  const format = (a: FormatAction) => handle.current?.format(a);
  const fileInput = useRef<HTMLInputElement>(null);
  const accept = useClientConfig().data?.allowed_upload_types.join(",");
  const at = useLinkBase(draft, linkBase);
  const userCard = useUserCard(panesEl, at.projectId);
  const refs = useNoteRefs(at.projectId, at.dir, docId, at.noteDir);
  const emojiList = useEmojis().data;
  const tagsClient = useQueryClient();
  const loadTags = useCallback(() => tagsClient.fetchQuery(tagsQueryOptions()), [tagsClient]);
  const emojis = useMemo(() => emojiMap(emojiList), [emojiList]);
  const embeds = useEmbeds();

  return (
    <div
      className={cn(
        "flex h-full min-h-0 flex-col bg-background",
        view.fullscreen && "fixed inset-0 z-50",
      )}
    >
      {/* Sized by its own width (the sidebar may take part of the screen). Narrow:
          title, then location and type, then the options bar. From 42rem: the title
          and the options share a row, location and type below. */}
      <div className="@container border-b">
        <div className="flex flex-col gap-2 px-3 py-2 md:px-4 @2xl:grid @2xl:grid-cols-[minmax(0,1fr)_auto] @2xl:items-center">
          {breadcrumb && <div className="min-w-0 @2xl:col-span-2">{breadcrumb}</div>}
          <div
            className={cn(
              "flex min-w-0 items-center gap-2 @2xl:col-start-1",
              breadcrumb ? "@2xl:row-start-2" : "@2xl:row-start-1",
            )}
          >
            <label htmlFor={titleId} className="sr-only">
              Title
            </label>
            <Input
              id={titleId}
              value={draft.title}
              onChange={(e) => onChange({ ...draftRef.current, title: e.target.value })}
              placeholder="Untitled"
              maxLength={200}
              readOnly={readOnly}
              className="h-9 min-w-0 flex-1 font-semibold text-base md:text-base"
            />
            <Button
              type="button"
              variant={detailsOpen ? "secondary" : "ghost"}
              size="icon"
              className="size-9 @xl:hidden"
              title="Location and type"
              aria-label="Location and type"
              aria-expanded={detailsOpen}
              aria-controls={detailsId}
              onClick={() => setDetailsOpen((o) => !o)}
            >
              <SlidersHorizontalIcon />
            </Button>
          </div>
          <div
            id={detailsId}
            className={cn(
              "flex-col gap-2 @xl:flex @xl:flex-row @xl:flex-wrap @xl:items-center @2xl:col-span-2",
              breadcrumb ? "@2xl:row-start-3" : "@2xl:row-start-2",
              detailsOpen ? "flex" : "hidden",
            )}
          >
            <LocationPicker
              value={{
                project_id: draft.projectId,
                collection_id: draft.collectionId,
                folder: draft.folder,
              }}
              onChange={(loc) =>
                onChange({
                  ...draftRef.current,
                  projectId: loc.project_id,
                  collectionId: loc.collection_id,
                  folder: loc.folder,
                })
              }
              readOnly={readOnly}
              classes={headerFields}
            />
            <div className={fieldRow}>
              <span className={fieldLabel} id={typeLabelId}>
                Type
              </span>
              <DocTypeSelect
                value={draft.type}
                labelledBy={typeLabelId}
                disabled={readOnly}
                className="h-9 min-w-0 flex-1 @xl:w-auto @xl:flex-none"
                onChange={(type) => {
                  const d = draftRef.current;
                  // An empty note (or one still holding a starter) gets the new type's starter.
                  const content = isStarterOrEmpty(d.content) ? starterContent(type) : d.content;
                  onChange({ ...d, type, content });
                }}
              />
            </div>
          </div>
          <div
            className={cn(
              "-mx-1 flex min-w-0 items-center gap-1 @2xl:col-start-2 @2xl:mx-0",
              breadcrumb ? "@2xl:row-start-2" : "@2xl:row-start-1",
            )}
          >
            <TocButton toc={toc} />
            <span className="flex-1 @2xl:hidden" />
            {actions}
          </div>
        </div>
      </div>
      {banner}
      <input
        ref={fileInput}
        type="file"
        multiple
        hidden
        accept={accept}
        onChange={(e) => {
          const files = [...(e.target.files ?? [])];
          e.target.value = ""; // the same file can be picked again
          handle.current?.upload(files);
        }}
      />
      <Toolbar
        onAction={format}
        onAttach={readOnly ? undefined : () => fileInput.current?.click()}
        onEmbed={(url) => handle.current?.insertParagraph(url)}
        disabled={readOnly || !showEditor}
        end={
          <>
            {!wide && (
              <IconButton
                label={showPreview ? "Edit" : "Preview"}
                onClick={() => view.setPreview(!showPreview)}
              >
                {showPreview ? <PencilIcon /> : <EyeIcon />}
              </IconButton>
            )}
            {wide && (
              <IconButton
                label={showPreview ? "Hide preview" : "Show preview"}
                pressed={showPreview}
                onClick={() => view.setPreview(!showPreview)}
              >
                <ColumnsIcon />
              </IconButton>
            )}
            <IconButton
              label={view.fullscreen ? "Exit fullscreen (Esc)" : "Fullscreen"}
              pressed={view.fullscreen}
              onClick={() => view.setFullscreen(!view.fullscreen)}
            >
              {view.fullscreen ? <Minimize2Icon /> : <Maximize2Icon />}
            </IconButton>
          </>
        }
      />
      <div
        ref={setPanesEl}
        className={cn("grid min-h-0 flex-1", showEditor && showPreview && "grid-cols-2")}
      >
        {showEditor && (
          <div className="min-h-0 min-w-0">
            <Suspense fallback={<EditorSkeleton />}>
              <MarkdownEditor
                value={draft.content}
                onChange={(content) => onChange({ ...draftRef.current, content })}
                readOnly={readOnly}
                fontSize={ep.editorFontSize}
                lineNumbers={ep.lineNumbers}
                wordWrap={ep.wordWrap}
                syntaxTheme={ep.syntaxTheme}
                dark={ep.dark}
                handleRef={handle}
                uploadFile={readOnly ? undefined : uploadFile}
                onScrollSync={(p) => previewScroll.current?.(p)}
                onSave={onSave}
                mentionSuggestions={readOnly ? undefined : refs.suggestions}
                tagSuggestions={readOnly ? undefined : loadTags}
                emojis={emojiList}
                onSelectionStats={selection.set}
              />
            </Suspense>
          </div>
        )}
        {showPreview && (
          <Suspense fallback={<EditorSkeleton />}>
            <Preview
              className={cn("min-h-0 min-w-0", showEditor && "border-l")}
              source={
                previewValues ? fillPlaceholders(draft.content, previewValues) : draft.content
              }
              projectId={at.projectId}
              dir={at.dir}
              noteDir={refs.dir}
              mentions={refs.mentions}
              mentionCards
              me={refs.me}
              docType={draft.type}
              emojis={emojis}
              embeds={embeds}
              syntaxTheme={ep.syntaxTheme}
              fontSize={ep.fontSize}
              font={ep.font}
              scrollRef={showEditor ? previewScroll : undefined}
              onScrollSync={showEditor ? (p) => handle.current?.scrollTo(p) : undefined}
            />
          </Suspense>
        )}
        {linkPreview}
        {userCard}
      </div>
      {footer && (
        <div className="flex min-h-8 items-center gap-x-3 border-t px-3 py-1 text-muted-foreground text-xs md:px-4">
          {footer}
          <SelectionCount store={selection} />
        </div>
      )}
    </div>
  );
}

// Narrow editors (phones): Close, Done and Save show only their icon, so
// Share, Export and ⋮ still fit in the row; the name stays in aria-label.
const ICON_ON_PHONE = "px-2 @md:px-3";

function ActionLabel({ children }: { children: ReactNode }) {
  return <span className="hidden @md:inline">{children}</span>;
}

/** "Discard unsaved changes?" before Close leaves the editor. */
function DiscardDialog({
  open,
  onOpenChange,
  onDiscard,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onDiscard: () => void;
}) {
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Discard unsaved changes?</AlertDialogTitle>
          <AlertDialogDescription>
            The editor closes without saving. Changes not saved yet are lost.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Keep editing</AlertDialogCancel>
          <AlertDialogAction variant="destructive" onClick={onDiscard}>
            Discard
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

/**
 * /new: an empty note, with the same header actions as the editor of a saved
 * note. Save creates it and keeps editing it at its /docs/... path; Done
 * creates it and opens its read view; Close (or Esc) goes back without saving.
 * Share, history and archive need a saved note, so they stay disabled.
 */
export function NewDocumentEditor({
  defaultProjectId,
  defaultCollectionId,
  defaultFolder = "",
  defaultType = DEFAULT_DOC_TYPE,
  initial,
}: {
  /** ?type=: the new note's type; it starts with that type's starter content. */
  defaultType?: DocType;
  /**
   * ?template=: start from a template instead of the type's starter. Its
   * {{title}} and {{project}} placeholders are filled when the note is
   * created, from the title and project chosen by then (the preview shows
   * them filled meanwhile).
   */
  initial?: {
    title: string;
    content: string;
    type: DocType;
    /**
     * The template it came from. A project template's links are written
     * from <project>/_templates/: they stay that way in the draft (preview
     * and uploads use that base) and the server rebases them on create. A
     * workspace template's note links are written from notes/_templates/
     * (the server rebases them too); it has no attachments, so uploads use
     * the draft's location.
     */
    template?: { id: number; projectId: number | null };
  };
  defaultProjectId?: number;
  /** Only used together with defaultProjectId (a collection belongs to one project). */
  defaultCollectionId?: number;
  defaultFolder?: string;
}) {
  const navigate = useNavigate();
  const router = useRouter();
  const canGoBack = useCanGoBack();
  const projects = useProjects();
  const create = useCreateDocument();
  const config = useClientConfig();
  const ep = useEditorPrefs();
  const [draft, setDraft] = useState<Draft>({
    title: initial?.title ?? "",
    projectId: null,
    collectionId: null,
    folder: "",
    content: initial?.content ?? starterContent(defaultType),
    type: initial?.type ?? defaultType,
  });
  // Which button started the save in flight ("Done" also leaves the editor).
  const [pending, setPending] = useState<"save" | "done" | null>(null);
  const [confirmClose, setConfirmClose] = useState(false);

  // Preselect ?project= (if writable), else the first writable project.
  const writable = writableProjects(projects.data);
  const fallback =
    writable.find((c) => c.id === defaultProjectId)?.id ??
    writable.find((c) => c.owned)?.id ??
    writable[0]?.id ??
    null;
  // ?collection= applies only to the ?project= it belongs to, and only once
  // that project's collections confirm it; ?folder= needs the collection.
  const defaultCollections = useCollections(defaultProjectId ?? null, {
    enabled: defaultCollectionId !== undefined,
  }).data;
  const presetCollection =
    fallback !== null &&
    fallback === defaultProjectId &&
    defaultCollections?.some((c) => c.id === defaultCollectionId)
      ? (defaultCollectionId ?? null)
      : null;
  const effective: Draft =
    draft.projectId === null
      ? {
          ...draft,
          projectId: fallback,
          collectionId: presetCollection,
          folder: presetCollection === null ? "" : defaultFolder,
        }
      : draft;
  // Untouched starter content alone is nothing to lose.
  const untouched = (d: Draft) =>
    initial
      ? d.title === initial.title && d.content === initial.content
      : d.title === "" && d.content === starterContent(d.type);
  const dirty = !untouched(effective);
  const tplProject = initial?.template?.projectId ?? null;
  const templateBase = useMemo<LinkBase | undefined>(
    () => (tplProject === null ? undefined : { projectId: tplProject, dir: "_templates" }),
    [tplProject],
  );
  const draftBase = useLinkBase(effective, templateBase);
  const fromWorkspace = initial?.template !== undefined && tplProject === null;
  const at: LinkBase = fromWorkspace
    ? { ...draftBase, noteDir: WORKSPACE_TEMPLATES_DIR }
    : draftBase;
  const uploadFile = useUploader(at, undefined, config.data?.max_upload_mb);
  const projectName = (id: number | null) => projects.data?.find((p) => p.id === id)?.name;
  const previewValues = initial
    ? notePlaceholders(effective.title, projectName(effective.projectId))
    : undefined;

  useWarnOnUnload(dirty && !create.isSuccess);
  // Set once the note is created (opening it isn't "leaving") or when Close
  // discards it (already confirmed), so the LeaveGuard stays quiet.
  const leaving = useRef(false);
  // An edit React has not rendered yet (Monaco updates outside React events),
  // so Esc right after typing still sees the change.
  const unrendered = useRef<Draft | null>(null);
  useEffect(() => {
    if (unrendered.current === draft) unrendered.current = null;
  }, [draft]);
  const onDraftChange = (d: Draft) => {
    unrendered.current = d;
    setDraft(d);
  };

  const latest = useRef(effective);
  latest.current = effective;
  // A content blacklist rule refused the last save: shown until the next edit.
  const [blocked, setBlocked] = useState<{ draft: Draft; message: string } | null>(null);
  function save(then: "save" | "done") {
    const d = latest.current;
    if (create.isPending) return;
    if (d.projectId === null) {
      toast.error("Choose a project first (or create one).");
      return;
    }
    setPending(then);
    create.mutate(
      {
        project_id: d.projectId,
        collection_id: d.collectionId,
        folder: d.folder,
        title: d.title,
        content: initial
          ? fillPlaceholders(d.content, notePlaceholders(d.title, projectName(d.projectId)))
          : d.content,
        type: d.type,
        // The server rebases the template's links for the note's dir.
        template_id: initial?.template?.id,
      },
      {
        onSuccess: (doc) => {
          leaving.current = true;
          toast.success("Saved");
          const edit = then === "save";
          const project = projects.data?.find((c) => c.id === doc.project_id);
          void navigate(
            project
              ? { ...documentLink(doc, project.slug, edit), replace: true }
              : {
                  to: "/d/$docId",
                  params: { docId: String(doc.id) },
                  search: edit ? { edit: true } : {},
                  replace: true,
                },
          );
        },
        onError: (err) => {
          const msg = contentBlockedMessage(err);
          if (msg) setBlocked({ draft: d, message: msg });
          toast.error(msg ?? apiErrorMessage(err, "Could not save the note."));
        },
        onSettled: () => setPending(null),
      },
    );
  }
  useSaveShortcut(() => save("save"));

  // Close: back to where the user came from (home if /new was opened directly).
  const discard = () => {
    leaving.current = true;
    if (canGoBack) router.history.back();
    else void navigate({ to: "/", replace: true });
  };
  const close = () => {
    const d = unrendered.current ?? latest.current;
    if (!untouched(d)) setConfirmClose(true);
    else discard();
  };

  const noProject = effective.projectId === null;
  const needsSave = "Save the note first";

  return (
    <>
      <PageTitle>{effective.title.trim() || "New note"}</PageTitle>
      <EditorShell
        draft={effective}
        onChange={onDraftChange}
        uploadFile={uploadFile}
        linkBase={initial?.template ? at : undefined}
        previewValues={previewValues}
        onSave={() => save("save")}
        onClose={close}
        banner={
          blocked &&
          blocked.draft.title === effective.title &&
          blocked.draft.content === effective.content ? (
            <ContentBlockedBanner message={blocked.message} />
          ) : undefined
        }
        actions={
          <>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={close}
              title="Close without saving (Esc)"
              aria-label="Close"
              className={ICON_ON_PHONE}
            >
              <XIcon />
              <ActionLabel>Close</ActionLabel>
            </Button>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => save("done")}
              disabled={noProject || create.isPending}
              title="Save the note and open it for reading"
              aria-label="Done"
              className={ICON_ON_PHONE}
            >
              <BookOpenIcon />
              <ActionLabel>{pending === "done" ? "Saving…" : "Done"}</ActionLabel>
            </Button>
            <Button
              type="button"
              size="sm"
              variant={ep.autosave ? "outline" : "default"}
              onClick={() => save("save")}
              disabled={noProject || create.isPending}
              title="Save and keep editing (Ctrl/Cmd+S)"
              aria-label="Save"
              className={ICON_ON_PHONE}
            >
              <SaveIcon />
              <ActionLabel>{pending === "save" ? "Saving…" : "Save"}</ActionLabel>
            </Button>
            {config.data?.public_sharing ? (
              <IconButton label={`Share — ${needsSave}`} onClick={() => {}} disabled>
                <Share2Icon />
              </IconButton>
            ) : (
              <IconButton label={`Copy link — ${needsSave}`} onClick={() => {}} disabled>
                <LinkIcon />
              </IconButton>
            )}
            <IconButton label={`Export — ${needsSave}`} onClick={() => {}} disabled>
              <FileDownIcon />
            </IconButton>
            <span className="hidden md:contents">
              <IconButton label={`Version history — ${needsSave}`} onClick={() => {}} disabled>
                <HistoryIcon />
              </IconButton>
              <IconButton label={`Archive note — ${needsSave}`} onClick={() => {}} disabled>
                <ArchiveIcon />
              </IconButton>
            </span>
            <IconButton label={`More options — ${needsSave}`} onClick={() => {}} disabled>
              <EllipsisVerticalIcon />
            </IconButton>
          </>
        }
        footer={
          <>
            <span>New note</span>
            <span className="ml-auto shrink-0 whitespace-nowrap" aria-live="polite">
              {create.isPending ? "Saving…" : "Not saved yet"}
            </span>
            <DocumentStats content={draft.content} />
          </>
        }
      />
      <LeaveGuard
        shouldBlock={(next, current) =>
          !untouched(unrendered.current ?? latest.current) &&
          !leaving.current &&
          !create.isPending &&
          next !== current
        }
      />
      <DiscardDialog open={confirmClose} onOpenChange={setConfirmClose} onDiscard={discard} />
    </>
  );
}

type SaveMode = "auto" | "explicit";

/**
 * /docs/<path>?edit=true: edit an existing note (without it, the read view). Saves send If-Match; a 409 opens the
 * conflict dialog. Autosave (preference) saves ~1 s after the last change,
 * with at most one request in flight; Save / Ctrl+S always save explicitly
 * (which also records a version). An edit lock (useEditLock) keeps a second
 * editor of the note read-only until the first one closes or is taken over.
 */
export function DocumentEditor({ doc }: { doc: Document }) {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const projects = useProjects();
  const update = useUpdateDocument();
  const config = useClientConfig();
  const ep = useEditorPrefs();

  // base = the server state the draft is built on (its version goes into If-Match).
  const [base, setBase] = useState<Base>(() => baseOf(doc));
  const [draft, setDraft] = useState<Draft>(() => draftOf(doc));
  const [conflict, setConflict] = useState<Document | null>(null);
  const [saving, setSaving] = useState(false);
  // The draft whose autosave failed: autosave pauses until the next edit.
  const [failed, setFailed] = useState<Draft | null>(null);
  // A content blacklist rule refused the save of this draft (422 content_blocked):
  // autosave stops until the next edit and the banner says why.
  const [blocked, setBlocked] = useState<{ draft: Draft; message: string } | null>(null);
  const [historyOpen, setHistoryOpen] = useState(false);
  // "Done" was pressed: back to the read view once everything is saved.
  const [exiting, setExiting] = useState(false);
  // "Close" with unsaved changes: asking whether to discard them.
  const [confirmClose, setConfirmClose] = useState(false);
  // Leaving without saving: the unmount flush below must not save.
  const discarding = useRef(false);
  // An edit React has not rendered yet (Monaco updates outside React events),
  // so Esc right after typing still sees the change.
  const unrendered = useRef<Draft | null>(null);
  const dirty = !sameDraft(draft, base.draft);
  useEffect(() => {
    if (unrendered.current === draft) unrendered.current = null;
  }, [draft]);
  const onDraftChange = (d: Draft) => {
    unrendered.current = d;
    setDraft(d);
  };

  // A newer server version (refetch, another tab) replaces a clean draft.
  if (doc.version > base.version && !dirty) {
    setBase(baseOf(doc));
    setDraft(draftOf(doc));
  }

  const project = projects.data?.find((c) => c.id === doc.project_id);
  // Effective access at the note's location (a collection override may differ from the project).
  const readOnly = !doc.can_write;
  // Templatize needs write at the note's location and at the project root
  // (project templates).
  const canTemplatize = !readOnly && (project?.can_write ?? false);
  const lock = useEditLock(doc.id, !readOnly);
  // Live events don't refetch this note under the draft (the lock loop and If-Match do).
  useLiveEditing(doc.id);
  // Another editor holds the lock: no edits or saves here until it is ours.
  const locked = lock.state.status === "blocked";
  // The /docs/... path of the saved note (the URL follows it after a save).
  const herePath = project
    ? documentPath({ project: project.slug, dir: doc.dir, slug: doc.slug })
    : null;
  // Uploads go to the saved location, like the links already in the content.
  const linkBase: LinkBase = { projectId: base.draft.projectId, dir: base.dir };
  const uploadFile = useUploader(linkBase, doc.id, config.data?.max_upload_mb);

  useWarnOnUnload(dirty);

  // Save logic reads the latest state through refs: it runs from timers,
  // shortcuts and Monaco callbacks.
  const latest = useRef({ draft, base, dirty, readOnly, locked, missing: doc.missing });
  latest.current = { draft, base, dirty, readOnly, locked, missing: doc.missing };
  const inFlight = useRef(false);
  const queued = useRef<SaveMode | null>(null);
  // Content was saved by autosave, which may have skipped the version snapshot.
  const unversioned = useRef(false);

  function save(mode: SaveMode, version?: number) {
    const {
      draft: sent,
      base: b,
      dirty: isDirty,
      readOnly: ro,
      locked: lk,
      missing,
    } = latest.current;
    if (ro || lk) return;
    if (inFlight.current) {
      if (mode === "explicit" || queued.current === null) queued.current = mode;
      return;
    }
    const v = version ?? b.version;
    if (mode === "auto" && !isDirty) return;
    if (mode === "explicit" && !isDirty && v === b.version && !missing && !unversioned.current) {
      return;
    }
    inFlight.current = true;
    setSaving(true);
    update.mutate(
      {
        id: doc.id,
        version: v,
        title: sent.title,
        project_id: sent.projectId ?? doc.project_id,
        collection_id: sent.collectionId,
        folder: sent.folder,
        content: sent.content,
        type: sent.type,
        autosave: mode === "auto",
        lockToken: lock.token,
      },
      {
        onSuccess: (saved) => {
          // The server normalizes the title (trim, "Untitled"), slugifies the
          // folder and, on a move, rebases attachment links in the content.
          const normalized = {
            title: saved.title,
            collectionId: saved.collection_id,
            folder: saved.folder,
            content: saved.content,
            type: saved.type ?? sent.type,
          };
          setBase({ version: saved.version, draft: { ...sent, ...normalized }, dir: saved.dir });
          setDraft((d) => {
            if (d === sent) return { ...d, ...normalized };
            // Keep edits made during the save; rebase their links like the server did.
            if (saved.content === sent.content) return d;
            const cats = qc.getQueryData<Project[]>(queryKeys.projects);
            const slug = (id: number | null) => cats?.find((c) => c.id === id)?.slug;
            const fromSlug = slug(b.draft.projectId);
            const toSlug = slug(saved.project_id);
            let content = rebaseAttachmentLinks(d.content, b.dir, saved.dir);
            if (fromSlug && toSlug) {
              content = rebaseNoteLinks(
                content,
                noteDir(fromSlug, b.dir),
                noteDir(toSlug, saved.dir),
              );
            }
            return { ...d, content };
          });
          setFailed(null);
          setBlocked(null);
          unversioned.current = mode === "auto";
          void qc.invalidateQueries({ queryKey: queryKeys.versions(doc.id) });
        },
        onError: (err) => {
          setExiting(false); // stay in the editor so the changes aren't lost
          const current = conflictCurrent(err);
          const holder = lockHolder(err);
          const blockedMsg = contentBlockedMessage(err);
          if (blockedMsg) {
            // Retrying can't help until the text changes.
            setBlocked({ draft: sent, message: blockedMsg });
            setFailed(sent);
            if (mode === "explicit") toast.error(blockedMsg);
          } else if (current) {
            setConflict(current);
          } else if (holder) {
            lock.lost(holder); // the banner explains; edits stay here
          } else {
            toast.error(apiErrorMessage(err, "Could not save the note."));
            if (mode === "auto") setFailed(sent);
          }
        },
        onSettled: () => {
          inFlight.current = false;
          setSaving(false); // the queued save runs after this re-render (see below)
        },
      },
    );
  }
  const saveRef = useRef(save);
  saveRef.current = save;

  // A save requested while another was in flight runs once state has caught up.
  useEffect(() => {
    if (saving || queued.current === null) return;
    const mode = queued.current;
    queued.current = null;
    saveRef.current(mode);
  }, [saving]);

  // Autosave: debounce after the last change; never while saving, in
  // conflict, locked, or while asking whether to discard the changes.
  const debounce = config.data?.autosave_debounce_ms || DEFAULT_AUTOSAVE_MS;
  useEffect(() => {
    if (!ep.autosave || !dirty || readOnly || locked || saving || conflict || confirmClose) return;
    if (failed === draft) return;
    const t = window.setTimeout(() => saveRef.current("auto"), debounce);
    return () => window.clearTimeout(t);
  }, [
    ep.autosave,
    dirty,
    readOnly,
    locked,
    saving,
    conflict,
    confirmClose,
    failed,
    draft,
    debounce,
  ]);

  // Leaving the note (SPA navigation) with a pending autosave: flush it.
  const autosaveRef = useRef(ep.autosave);
  autosaveRef.current = ep.autosave;
  useEffect(
    () => () => {
      if (autosaveRef.current && latest.current.dirty && !inFlight.current && !discarding.current) {
        saveRef.current("auto");
      }
    },
    [],
  );

  useSaveShortcut(() => save("explicit"));

  // Done: save what's pending, then show the read view. Waits for a save in
  // flight; edits made meanwhile are saved too. A failed save or a conflict
  // cancels it, so nothing unsaved is left behind.
  // With split view open (?split= kept while editing), back to both panes on
  // the same path: the route keeps the URL on the left note's current path.
  const inSplit = useRouterState({
    select: (st) => (st.location.search as DocumentSearch).split !== undefined,
  });
  const exitToView = () =>
    void navigate(
      inSplit
        ? {
            to: "/docs/$",
            params: (p: { _splat?: string }) => p,
            search: (prev: DocumentSearch) => withoutEdit(prev),
            state: (st) => st,
            replace: true,
          }
        : project
          ? { ...documentLink(doc, project.slug), replace: true }
          : { to: "/d/$docId", params: { docId: String(doc.id) }, replace: true },
    );
  const exitRef = useRef(exitToView);
  exitRef.current = exitToView;
  useEffect(() => {
    if (!exiting || saving) return;
    if (locked)
      setExiting(false); // nothing can be saved; Done now asks like Close
    else if (dirty && !readOnly) saveRef.current("explicit");
    else exitRef.current();
  }, [exiting, saving, dirty, readOnly, locked]);

  // Close (or Esc): back to the read view without saving. Changes autosave
  // already sent stay saved; unsaved ones are dropped after a confirmation.
  const discard = () => {
    discarding.current = true;
    queued.current = null;
    exitToView();
  };
  const close = () => {
    const { draft: d, base: b, readOnly: ro } = latest.current;
    if (!ro && !sameDraft(unrendered.current ?? d, b.draft)) setConfirmClose(true);
    else discard();
  };

  let status: ReactNode;
  if (saving) status = "Saving…";
  else if (locked) status = dirty ? <span className="text-destructive">Not saved</span> : "Locked";
  else if (conflict) status = <span className="text-destructive">Conflict</span>;
  else if (blocked && blocked.draft === draft)
    status = <span className="text-destructive">Not saved: blocked</span>;
  else if (failed && failed === draft) status = <span className="text-destructive">Not saved</span>;
  else if (dirty) status = ep.autosave ? "Unsaved changes…" : "Unsaved changes";
  else status = "Saved";

  return (
    <>
      <PageTitle>{draft.title.trim() || "Untitled"}</PageTitle>
      <EditorShell
        breadcrumb={<DocumentBreadcrumb doc={doc} className="ml-0" />}
        draft={draft}
        onChange={onDraftChange}
        readOnly={readOnly || locked}
        uploadFile={uploadFile}
        onSave={() => save("explicit")}
        onClose={close}
        linkBase={linkBase}
        docId={doc.id}
        actions={
          <>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={close}
              title="Close without saving (Esc)"
              aria-label="Close"
              className={ICON_ON_PHONE}
            >
              <XIcon />
              <ActionLabel>Close</ActionLabel>
            </Button>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              // Locked: nothing can be saved, so Done is Close (asks about unsaved changes).
              onClick={() => (locked ? close() : setExiting(true))}
              disabled={exiting}
              title="Back to reading (saves pending changes)"
              aria-label="Done"
              className={ICON_ON_PHONE}
            >
              <BookOpenIcon />
              <ActionLabel>{exiting ? "Saving…" : "Done"}</ActionLabel>
            </Button>
            {!readOnly && (
              <Button
                type="button"
                size="sm"
                variant={ep.autosave ? "outline" : "default"}
                onClick={() => save("explicit")}
                disabled={locked || (saving && !ep.autosave)}
                title={
                  ep.autosave ? "Save now and record a version (Ctrl/Cmd+S)" : "Save (Ctrl/Cmd+S)"
                }
                aria-label="Save"
                className={ICON_ON_PHONE}
              >
                <SaveIcon />
                <ActionLabel>Save</ActionLabel>
              </Button>
            )}
            <ShareMenu doc={doc} canWrite={!readOnly} />
            <ExportMenu
              note={{ ...doc, title: draft.title, content: draft.content, type: draft.type }}
            />
            {/* Phones: history and archive move into the ⋮ menu. */}
            <span className="hidden md:contents">
              <IconButton label="Version history" onClick={() => setHistoryOpen(true)}>
                <HistoryIcon />
              </IconButton>
              {!readOnly && !locked && <ArchiveButton doc={doc} />}
            </span>
            <DocumentMenu
              doc={doc}
              onHistory={() => setHistoryOpen(true)}
              canArchive={!readOnly && !locked}
              canTemplatize={canTemplatize}
              current={draft}
            />
          </>
        }
        banner={
          <>
            {lock.state.status === "blocked" && (
              <LockBanner
                holder={lock.state.holder}
                lost={lock.state.lost}
                dirty={dirty}
                prefs={ep.prefs}
                onTakeOver={lock.takeOver}
              />
            )}
            {blocked && blocked.draft === draft && (
              <ContentBlockedBanner message={blocked.message} />
            )}
            {(doc.missing || readOnly) && (
              <div className="flex flex-col gap-2 border-b px-3 py-2 md:px-4">
                {doc.missing && (
                  <p role="alert" className="flex items-center gap-2 text-sm">
                    <TriangleAlertIcon className="size-4 shrink-0 text-amber-500" />
                    The file of this note is missing on disk. Saving writes it again.
                  </p>
                )}
                {readOnly && (
                  <p className="text-muted-foreground text-sm">
                    Read-only: you can view this project but not edit it.
                  </p>
                )}
              </div>
            )}
          </>
        }
        footer={
          <>
            <LastModified
              at={doc.updated_at}
              by={doc.updated_by?.username}
              prefs={ep.prefs}
              externalAt={doc.external_edit_at}
            />
            {!readOnly && (
              <span className="ml-auto shrink-0 whitespace-nowrap" aria-live="polite">
                {status}
              </span>
            )}
            <DocumentStats content={draft.content} className={readOnly ? "ml-auto" : undefined} />
          </>
        }
      />
      <VersionHistory
        open={historyOpen}
        onOpenChange={setHistoryOpen}
        doc={doc}
        baseVersion={base.version}
        current={draft.content}
        dirty={dirty}
        readOnly={readOnly || locked}
        prefs={ep.prefs}
        syntaxTheme={ep.syntaxTheme}
        dark={ep.dark}
        onRestored={(saved) => {
          setBase(baseOf(saved));
          setDraft(draftOf(saved));
          setFailed(null);
          unversioned.current = false;
        }}
      />
      <LeaveGuard
        shouldBlock={(next, current) => {
          // Autosave saves on the way out (unmount flush), unless locked;
          // Close/Esc asked already.
          const { draft: shown, base: b, readOnly: ro, locked: lk } = latest.current;
          const changed = !sameDraft(unrendered.current ?? shown, b.draft);
          if (!changed || ro || discarding.current || next === current) return false;
          if (autosaveRef.current && !lk) return false;
          // The URL following this note after a rename or move is not leaving it.
          return next !== herePath;
        }}
      />
      <DiscardDialog open={confirmClose} onOpenChange={setConfirmClose} onDiscard={discard} />
      <ConflictDialog
        current={conflict}
        mine={draft.content}
        onOpenChange={(open) => !open && setConflict(null)}
        onKeepMine={() => {
          const v = conflict?.version;
          setConflict(null);
          if (v !== undefined) save("explicit", v);
        }}
        onTakeTheirs={() => {
          if (conflict) {
            setBase(baseOf(conflict));
            setDraft(draftOf(conflict));
          }
          setConflict(null);
        }}
      />
    </>
  );
}

/** A content blacklist rule refused the save; the server's message names the matched text. */
function ContentBlockedBanner({ message }: { message: string }) {
  return (
    <div className="border-b px-3 py-2 md:px-4">
      <p role="alert" className="flex items-center gap-2 text-destructive text-sm">
        <TriangleAlertIcon className="size-4 shrink-0" />
        <span>Not saved: {message} Change the text and save again.</span>
      </p>
    </div>
  );
}
