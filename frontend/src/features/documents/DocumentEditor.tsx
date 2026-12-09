import { useQueryClient } from "@tanstack/react-query";
import { useCanGoBack, useNavigate, useRouter } from "@tanstack/react-router";
import {
  ArchiveIcon,
  BookOpenIcon,
  ColumnsIcon,
  EllipsisVerticalIcon,
  EyeIcon,
  HistoryIcon,
  LinkIcon,
  Maximize2Icon,
  Minimize2Icon,
  PencilIcon,
  SaveIcon,
  Share2Icon,
  TriangleAlertIcon,
  XIcon,
} from "lucide-react";
import { lazy, type ReactNode, Suspense, useEffect, useId, useRef, useState } from "react";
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
  relativeFromFolder,
  uploadMarkdown,
} from "@/features/editor/links";
import type { EditorHandle } from "@/features/editor/MarkdownEditor";
import { loadMarkdownEditor, loadPreview } from "@/features/editor/preload";
import type { ScrollPos } from "@/features/editor/scroll-sync";
import { Toolbar } from "@/features/editor/Toolbar";
import { VersionHistory } from "@/features/editor/VersionHistory";
import { useTheme } from "@/features/theme/theme-provider";
import { PageTitle } from "@/features/topnav/slot";
import { uploadAttachment } from "@/lib/api/attachments";
import { useCategories, writableCategories } from "@/lib/api/categories";
import { useClientConfig } from "@/lib/api/config";
import { conflictCurrent, useCreateDocument, useUpdateDocument } from "@/lib/api/documents";
import { apiErrorMessage } from "@/lib/api/errors";
import { queryKeys } from "@/lib/api/keys";
import { lockHolder } from "@/lib/api/locks";
import { usePreferences } from "@/lib/api/preferences";
import type { Category, Document } from "@/lib/api/types";
import { documentPath } from "@/lib/doc-path";
import { loadJSON, saveJSON } from "@/lib/storage";
import { DESKTOP_QUERY, useMediaQuery } from "@/lib/use-media-query";
import { cn } from "@/lib/utils";
import { CategorySelect } from "./CategorySelect";
import { ConflictDialog } from "./ConflictDialog";
import { ArchiveButton, IconButton } from "./DocumentActions";
import { DocumentMenu } from "./DocumentMenu";
import { DocumentStats } from "./DocumentStats";
import { useEditLock } from "./edit-lock";
import { FolderInput } from "./FolderInput";
import { LastModified } from "./LastModified";
import { LeaveGuard } from "./LeaveGuard";
import { LockBanner } from "./LockBanner";
import { documentLink } from "./links";
import { useNoteRefs } from "./note-refs";
import { ShareMenu } from "./ShareMenu";

// Monaco and the preview (markdown-it, DOMPurify, shiki) live in their own chunks.
const MarkdownEditor = lazy(loadMarkdownEditor);
const Preview = lazy(loadPreview);

const DEFAULT_AUTOSAVE_MS = 1000;
const PREVIEW_KEY = "editor.preview";
// Editor header fields: labelled rows on phones, one compact row from md up.
const fieldRow = "flex w-full items-center gap-2 md:contents";
const fieldLabel = "w-18 shrink-0 text-muted-foreground text-sm md:sr-only";

interface Draft {
  title: string;
  categoryId: number | null;
  /** Folder as typed; the server slugifies it ("API docs/v2" → "api-docs/v2"). */
  folder: string;
  content: string;
}

function draftOf(d: Document): Draft {
  return { title: d.title, categoryId: d.category_id, folder: d.folder, content: d.content };
}

function sameDraft(a: Draft, b: Draft) {
  return (
    a.title === b.title &&
    a.categoryId === b.categoryId &&
    a.folder === b.folder &&
    a.content === b.content
  );
}

/** Editor-related preferences with safe defaults while they load. */
function useEditorPrefs() {
  const prefs = usePreferences().data;
  const { resolvedTheme } = useTheme();
  return {
    prefs,
    fontSize: prefs?.note_text_size ?? 16,
    syntaxTheme: prefs?.syntax_theme ?? DEFAULT_SYNTAX_THEME,
    autosave: prefs?.autosave ?? true,
    dark: resolvedTheme === "dark",
  };
}

/**
 * Calls the latest onSave on Ctrl/Cmd+S anywhere on the page. Monaco handles
 * the shortcut itself while focused (and marks the event handled), so this
 * skips already-handled events to save only once.
 */
function useSaveShortcut(onSave: () => void) {
  const ref = useRef(onSave);
  ref.current = onSave;
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.defaultPrevented) return;
      if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === "s") {
        e.preventDefault();
        ref.current();
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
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

/**
 * Fullscreen and preview toggles. Esc leaves fullscreen, else calls onClose
 * (if given); never when a dialog, menu or editor widget already used it.
 */
function useViewState(onClose?: () => void) {
  const [fullscreen, setFullscreen] = useState(false);
  const [preview, setPreviewState] = useState(() => loadJSON(PREVIEW_KEY) !== false);
  const setPreview = (on: boolean) => {
    saveJSON(PREVIEW_KEY, on);
    setPreviewState(on);
  };
  const closeRef = useRef(onClose);
  closeRef.current = onClose;
  const fullscreenRef = useRef(fullscreen);
  fullscreenRef.current = fullscreen;
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.key !== "Escape" || e.defaultPrevented || e.isComposing) return;
      if (document.querySelector("[role=dialog], [role=alertdialog]")) return;
      if (fullscreenRef.current) {
        e.preventDefault();
        setFullscreen(false);
      } else if (closeRef.current) {
        e.preventDefault();
        closeRef.current();
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  return { fullscreen, setFullscreen, preview, setPreview };
}

/** Uploads a pasted, dropped or picked file into the draft's category and returns its relative Markdown link. */
function useUploader(
  draft: Draft,
  documentId: number | undefined,
  maxUploadMB: number | undefined,
) {
  const ref = useRef({ draft, documentId, maxUploadMB });
  ref.current = { draft, documentId, maxUploadMB };
  return async (file: File): Promise<string | null> => {
    const { draft: d, documentId: docId, maxUploadMB: max } = ref.current;
    if (d.categoryId === null) {
      toast.error("Choose a category before adding files.");
      return null;
    }
    if (max && file.size > max * 1024 * 1024) {
      toast.error(`${file.name} is larger than ${max} MB.`);
      return null;
    }
    try {
      const a = await uploadAttachment(d.categoryId, file, docId);
      return uploadMarkdown(a.name, a.mime_type, relativeFromFolder(d.folder, a.path));
    } catch (err) {
      toast.error(apiErrorMessage(err, `Could not upload ${file.name}.`));
      return null;
    }
  };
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
  footer?: ReactNode;
  uploadFile: (file: File) => Promise<string | null>;
  onSave: () => void;
  /** Esc (outside fullscreen, dialogs and editor widgets) calls this. */
  onClose?: () => void;
  /**
   * Where the content's relative attachment links point (the saved location).
   * Defaults to the draft's; differs while a move to another folder or
   * category is not saved yet (the server rebases the links on save).
   */
  linkBase?: { categoryId: number | null; folder: string };
  /** The saved note (absent for a new one): left out of the "@" note suggestions. */
  docId?: number;
}

/** Title / category / folder header, toolbar, Monaco + preview, footer. */
function EditorShell({
  draft,
  onChange,
  readOnly,
  actions,
  banner,
  footer,
  uploadFile,
  onSave,
  onClose,
  linkBase,
  docId,
}: ShellProps) {
  const titleId = useId();
  const categoryId = useId();
  const folderId = useId();
  const ep = useEditorPrefs();
  const view = useViewState(onClose);
  const wide = useMediaQuery(DESKTOP_QUERY);
  const handle = useRef<EditorHandle | null>(null);
  const previewScroll = useRef<((pos: ScrollPos) => void) | null>(null);
  // Latest draft for the editor's onChange (Monaco calls it outside React's render).
  const draftRef = useRef(draft);
  draftRef.current = draft;

  const showPreview = view.preview;
  const showEditor = !showPreview || wide;
  const format = (a: FormatAction) => handle.current?.format(a);
  const fileInput = useRef<HTMLInputElement>(null);
  const accept = useClientConfig().data?.allowed_upload_types.join(",");
  const at = linkBase ?? draft;
  const refs = useNoteRefs(at.categoryId, at.folder, docId);

  return (
    <div
      className={cn(
        "flex h-full min-h-0 flex-col bg-background",
        view.fullscreen && "fixed inset-0 z-50",
      )}
    >
      <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2 md:px-4">
        {/* Phones: one row per field with a visible label; md+: one compact row. */}
        <div className={fieldRow}>
          <label htmlFor={categoryId} className={fieldLabel}>
            Category
          </label>
          <CategorySelect
            id={categoryId}
            value={draft.categoryId}
            onChange={(id) => onChange({ ...draftRef.current, categoryId: id })}
            disabled={readOnly}
            className="min-w-0 flex-1 md:w-48 md:flex-none"
          />
        </div>
        <div className={fieldRow}>
          <label htmlFor={folderId} className={fieldLabel}>
            Folder
          </label>
          <FolderInput
            id={folderId}
            categoryId={draft.categoryId}
            value={draft.folder}
            onChange={(folder) => onChange({ ...draftRef.current, folder })}
            readOnly={readOnly}
            className="min-w-0 flex-1 md:w-40 md:flex-none"
          />
        </div>
        <div className={fieldRow}>
          <label htmlFor={titleId} className={fieldLabel}>
            Title
          </label>
          <Input
            id={titleId}
            value={draft.title}
            onChange={(e) => onChange({ ...draftRef.current, title: e.target.value })}
            placeholder="Untitled"
            maxLength={200}
            readOnly={readOnly}
            className="h-9 min-w-0 flex-1 font-semibold text-base md:min-w-40 md:text-base"
          />
        </div>
        <div className="flex items-center gap-1">{actions}</div>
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
      <div className={cn("grid min-h-0 flex-1", showEditor && showPreview && "grid-cols-2")}>
        {showEditor && (
          <div className="min-h-0 min-w-0">
            <Suspense fallback={<EditorSkeleton />}>
              <MarkdownEditor
                value={draft.content}
                onChange={(content) => onChange({ ...draftRef.current, content })}
                readOnly={readOnly}
                fontSize={ep.fontSize}
                syntaxTheme={ep.syntaxTheme}
                dark={ep.dark}
                handleRef={handle}
                uploadFile={readOnly ? undefined : uploadFile}
                onScrollSync={(p) => previewScroll.current?.(p)}
                onSave={onSave}
                mentionSuggestions={readOnly ? undefined : refs.suggestions}
              />
            </Suspense>
          </div>
        )}
        {showPreview && (
          <Suspense fallback={<EditorSkeleton />}>
            <Preview
              className={cn("min-h-0 min-w-0", showEditor && "border-l")}
              source={draft.content}
              categoryId={at.categoryId}
              folder={at.folder}
              noteDir={refs.dir}
              mentions={refs.mentions}
              me={refs.me}
              syntaxTheme={ep.syntaxTheme}
              fontSize={ep.fontSize}
              scrollRef={showEditor ? previewScroll : undefined}
              onScrollSync={showEditor ? (p) => handle.current?.scrollTo(p) : undefined}
            />
          </Suspense>
        )}
      </div>
      {footer && (
        <div className="flex min-h-8 items-center gap-x-3 border-t px-3 py-1 text-muted-foreground text-xs md:px-4">
          {footer}
        </div>
      )}
    </div>
  );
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
  defaultCategoryId,
  defaultFolder = "",
}: {
  defaultCategoryId?: number;
  defaultFolder?: string;
}) {
  const navigate = useNavigate();
  const router = useRouter();
  const canGoBack = useCanGoBack();
  const categories = useCategories();
  const create = useCreateDocument();
  const config = useClientConfig();
  const ep = useEditorPrefs();
  const [draft, setDraft] = useState<Draft>({
    title: "",
    categoryId: null,
    folder: defaultFolder,
    content: "",
  });
  // Which button started the save in flight ("Done" also leaves the editor).
  const [pending, setPending] = useState<"save" | "done" | null>(null);
  const [confirmClose, setConfirmClose] = useState(false);

  // Preselect ?category= (if writable), else the first writable category.
  const writable = writableCategories(categories.data);
  const fallback =
    writable.find((c) => c.id === defaultCategoryId)?.id ??
    writable.find((c) => c.owned)?.id ??
    writable[0]?.id ??
    null;
  const effective: Draft = draft.categoryId === null ? { ...draft, categoryId: fallback } : draft;
  const dirty = effective.title !== "" || effective.content !== "";
  const uploadFile = useUploader(effective, undefined, config.data?.max_upload_mb);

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
  function save(then: "save" | "done") {
    const d = latest.current;
    if (create.isPending) return;
    if (d.categoryId === null) {
      toast.error("Choose a category first (or create one).");
      return;
    }
    setPending(then);
    create.mutate(
      { category_id: d.categoryId, folder: d.folder, title: d.title, content: d.content },
      {
        onSuccess: (doc) => {
          leaving.current = true;
          toast.success("Saved");
          const edit = then === "save";
          const category = categories.data?.find((c) => c.id === doc.category_id);
          void navigate(
            category
              ? { ...documentLink(doc, category.slug, edit), replace: true }
              : {
                  to: "/d/$docId",
                  params: { docId: String(doc.id) },
                  search: edit ? { edit: true } : {},
                  replace: true,
                },
          );
        },
        onError: (err) => toast.error(apiErrorMessage(err, "Could not save the note.")),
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
    if (d.title !== "" || d.content !== "") setConfirmClose(true);
    else discard();
  };

  const noCategory = effective.categoryId === null;
  const needsSave = "Save the note first";

  return (
    <>
      <PageTitle>{effective.title.trim() || "New note"}</PageTitle>
      <EditorShell
        draft={effective}
        onChange={onDraftChange}
        uploadFile={uploadFile}
        onSave={() => save("save")}
        onClose={close}
        actions={
          <>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={close}
              title="Close without saving (Esc)"
            >
              <XIcon />
              Close
            </Button>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => save("done")}
              disabled={noCategory || create.isPending}
              title="Save the note and open it for reading"
            >
              <BookOpenIcon />
              {pending === "done" ? "Saving…" : "Done"}
            </Button>
            <Button
              type="button"
              size="sm"
              variant={ep.autosave ? "outline" : "default"}
              onClick={() => save("save")}
              disabled={noCategory || create.isPending}
              title="Save and keep editing (Ctrl/Cmd+S)"
            >
              <SaveIcon />
              {pending === "save" ? "Saving…" : "Save"}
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
          dirty && !leaving.current && !create.isPending && next !== current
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
  const categories = useCategories();
  const update = useUpdateDocument();
  const config = useClientConfig();
  const ep = useEditorPrefs();

  // base = the server state the draft is built on (its version goes into If-Match).
  const [base, setBase] = useState<{ version: number; draft: Draft }>(() => ({
    version: doc.version,
    draft: draftOf(doc),
  }));
  const [draft, setDraft] = useState<Draft>(() => draftOf(doc));
  const [conflict, setConflict] = useState<Document | null>(null);
  const [saving, setSaving] = useState(false);
  // The draft whose autosave failed: autosave pauses until the next edit.
  const [failed, setFailed] = useState<Draft | null>(null);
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
    setBase({ version: doc.version, draft: draftOf(doc) });
    setDraft(draftOf(doc));
  }

  const category = categories.data?.find((c) => c.id === doc.category_id);
  const readOnly = categories.isSuccess && !category?.can_write;
  const lock = useEditLock(doc.id, !readOnly);
  // Another editor holds the lock: no edits or saves here until it is ours.
  const locked = lock.state.status === "blocked";
  // The /docs/... path of the saved note (the URL follows it after a save).
  const herePath = category
    ? documentPath({ category: category.slug, folder: doc.folder, slug: doc.slug })
    : null;
  // Uploads go to the saved location, like the links already in the content.
  const uploadFile = useUploader(base.draft, doc.id, config.data?.max_upload_mb);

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
        category_id: sent.categoryId ?? doc.category_id,
        folder: sent.folder,
        content: sent.content,
        autosave: mode === "auto",
        lockToken: lock.token,
      },
      {
        onSuccess: (saved) => {
          // The server normalizes the title (trim, "Untitled"), slugifies the
          // folder and, on a move, rebases attachment links in the content.
          const normalized = { title: saved.title, folder: saved.folder, content: saved.content };
          setBase({ version: saved.version, draft: { ...sent, ...normalized } });
          setDraft((d) => {
            if (d === sent) return { ...d, ...normalized };
            // Keep edits made during the save; rebase their links like the server did.
            if (saved.content === sent.content) return d;
            const cats = qc.getQueryData<Category[]>(queryKeys.categories);
            const slug = (id: number | null) => cats?.find((c) => c.id === id)?.slug;
            const fromSlug = slug(b.draft.categoryId);
            const toSlug = slug(saved.category_id);
            let content = rebaseAttachmentLinks(d.content, b.draft.folder, saved.folder);
            if (fromSlug && toSlug) {
              content = rebaseNoteLinks(
                content,
                noteDir(fromSlug, b.draft.folder),
                noteDir(toSlug, saved.folder),
              );
            }
            return { ...d, content };
          });
          setFailed(null);
          unversioned.current = mode === "auto";
          void qc.invalidateQueries({ queryKey: queryKeys.versions(doc.id) });
        },
        onError: (err) => {
          setExiting(false); // stay in the editor so the changes aren't lost
          const current = conflictCurrent(err);
          const holder = lockHolder(err);
          if (current) {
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
  const exitToView = () =>
    void navigate(
      category
        ? { ...documentLink(doc, category.slug), replace: true }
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
  else if (failed && failed === draft) status = <span className="text-destructive">Not saved</span>;
  else if (dirty) status = ep.autosave ? "Unsaved changes…" : "Unsaved changes";
  else status = "Saved";

  return (
    <>
      <PageTitle>{draft.title.trim() || "Untitled"}</PageTitle>
      <EditorShell
        draft={draft}
        onChange={onDraftChange}
        readOnly={readOnly || locked}
        uploadFile={uploadFile}
        onSave={() => save("explicit")}
        onClose={close}
        linkBase={base.draft}
        docId={doc.id}
        actions={
          <>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={close}
              title="Close without saving (Esc)"
            >
              <XIcon />
              Close
            </Button>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              // Locked: nothing can be saved, so Done is Close (asks about unsaved changes).
              onClick={() => (locked ? close() : setExiting(true))}
              disabled={exiting}
              title="Back to reading (saves pending changes)"
            >
              <BookOpenIcon />
              {exiting ? "Saving…" : "Done"}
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
              >
                <SaveIcon />
                Save
              </Button>
            )}
            <ShareMenu doc={doc} canWrite={!readOnly} />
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
                    Read-only: you can view this category but not edit it.
                  </p>
                )}
              </div>
            )}
          </>
        }
        footer={
          <>
            <LastModified at={doc.updated_at} by={doc.updated_by?.username} prefs={ep.prefs} />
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
        fontSize={ep.fontSize}
        dark={ep.dark}
        onRestored={(saved) => {
          setBase({ version: saved.version, draft: draftOf(saved) });
          setDraft(draftOf(saved));
          setFailed(null);
          unversioned.current = false;
        }}
      />
      <LeaveGuard
        shouldBlock={(next, current) => {
          // Autosave saves on the way out (unmount flush), unless locked;
          // Close/Esc asked already.
          const { dirty: d, readOnly: ro, locked: lk } = latest.current;
          if (!d || ro || discarding.current || next === current) return false;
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
            setBase({ version: conflict.version, draft: draftOf(conflict) });
            setDraft(draftOf(conflict));
          }
          setConflict(null);
        }}
      />
    </>
  );
}
