// Template editor (/templates/<id>, /templates/new): name, scope, type and
// the Markdown body, with the same Monaco editor and preview as notes. An
// explicit Save; no autosave, locks or versions. Project templates take
// attachments (into the project's _attachments/, linked from
// <project>/_templates/ as ../_attachments/<name>); workspace ones don't.
import { useNavigate } from "@tanstack/react-router";
import ColumnsIcon from "lucide-react/icons/columns-2";
import EyeIcon from "lucide-react/icons/eye";
import Maximize2Icon from "lucide-react/icons/maximize-2";
import Minimize2Icon from "lucide-react/icons/minimize-2";
import PencilIcon from "lucide-react/icons/pencil";
import SaveIcon from "lucide-react/icons/save";
import Trash2Icon from "lucide-react/icons/trash-2";
import TriangleAlertIcon from "lucide-react/icons/triangle-alert";
import { lazy, Suspense, useEffect, useId, useMemo, useRef, useState } from "react";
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { DocTypeSelect } from "@/features/documents/DocTypeSelect";
import { IconButton } from "@/features/documents/DocumentActions";
import { isStarterOrEmpty, starterContent } from "@/features/documents/doc-types";
import { LeaveGuard } from "@/features/documents/LeaveGuard";
import { editorTextSize, noteFont } from "@/features/documents/reading";
import type { FormatAction } from "@/features/editor/format";
import { DEFAULT_SYNTAX_THEME } from "@/features/editor/highlight";
import { attachmentNames, relativeFromDir, uploadMarkdown } from "@/features/editor/links";
import type { EditorHandle } from "@/features/editor/MarkdownEditor";
import { loadMarkdownEditor, loadPreview } from "@/features/editor/preload";
import { SelectionCount, useSelectionStore } from "@/features/editor/SelectionCount";
import { Toolbar } from "@/features/editor/Toolbar";
import { useViewState } from "@/features/editor/view-state";
import { useEmbeds } from "@/features/embeds/use-embeds";
import { useTheme } from "@/features/theme/theme-provider";
import { PageTitle } from "@/features/topnav/slot";
import { uploadAttachment } from "@/lib/api/attachments";
import { useMe } from "@/lib/api/auth";
import { useClientConfig } from "@/lib/api/config";
import { emojiMap, useEmojis } from "@/lib/api/emojis";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import { useProjects, writableProjects } from "@/lib/api/projects";
import { useCreateTemplate, useDeleteTemplate, useUpdateTemplate } from "@/lib/api/templates";
import type { DocType, Template } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";
import { DESKTOP_QUERY, useMediaQuery } from "@/lib/use-media-query";
import { useShortcut, useShortcuts } from "@/lib/use-shortcuts";
import { cn } from "@/lib/utils";
import { PLACEHOLDERS } from "./placeholders";

const MarkdownEditor = lazy(loadMarkdownEditor);
const Preview = lazy(loadPreview);

const WORKSPACE = "workspace";
/** A template file's directory relative to its project. */
const TEMPLATES_DIR = "_templates";
const NO_FILES = "Workspace templates can't hold files: move the template into a project first.";
const WORKSPACE_FILES =
  "Workspace templates can't hold files: remove the attached files or choose a project before saving.";

interface Draft {
  name: string;
  /** null = workspace template. */
  projectId: number | null;
  type: DocType;
  content: string;
}

function EditorSkeleton() {
  return (
    <div className="flex flex-col gap-2 p-4">
      <Skeleton className="h-4 w-2/3" />
      <Skeleton className="h-4 w-1/2" />
    </div>
  );
}

/**
 * Edits template (or a new one when absent; defaultProjectId preselects the
 * scope). Read-only when the user can't manage it.
 */
export function TemplateEditor({
  template,
  defaultProjectId,
}: {
  template?: Template;
  defaultProjectId?: number;
}) {
  const navigate = useNavigate();
  const me = useMe().data;
  const projects = useProjects();
  const writable = writableProjects(projects.data);
  const prefs = usePreferences().data;
  const { resolvedTheme } = useTheme();
  const wide = useMediaQuery(DESKTOP_QUERY);
  const emojiList = useEmojis().data;
  const emojis = useMemo(() => emojiMap(emojiList), [emojiList]);
  const embeds = useEmbeds();
  const create = useCreateTemplate();
  const update = useUpdateTemplate();
  const del = useDeleteTemplate();
  const nameId = useId();
  const scopeId = useId();
  const typeId = useId();
  const handle = useRef<EditorHandle | null>(null);
  const selection = useSelectionStore();
  const fileInput = useRef<HTMLInputElement>(null);
  const config = useClientConfig().data;
  const view = useViewState();
  const [confirmDelete, setConfirmDelete] = useState(false);

  const isNew = template === undefined;
  const readOnly = !isNew && !template.can_manage;
  const fallbackScope =
    writable.find((p) => p.id === defaultProjectId)?.id ??
    (me?.is_admin ? null : (writable[0]?.id ?? null));
  const initial = (): Draft => ({
    name: template?.name ?? "",
    projectId: template ? template.project_id : fallbackScope,
    type: template?.type ?? "documentation",
    content: template?.content ?? "",
  });
  const [saved, setSaved] = useState<Draft>(initial);
  const [draft, setDraft] = useState<Draft>(initial);
  // The writable projects load after the first render: apply the default scope then.
  const scopeTouched = useRef(false);
  useEffect(() => {
    if (!isNew || scopeTouched.current) return;
    setDraft((d) => ({ ...d, projectId: fallbackScope }));
    setSaved((d) => ({ ...d, projectId: fallbackScope }));
  }, [isNew, fallbackScope]);
  const draftRef = useRef(draft);
  draftRef.current = draft;

  const dirty =
    draft.name !== saved.name ||
    (!isNew && draft.projectId !== saved.projectId) ||
    draft.type !== saved.type ||
    draft.content !== saved.content ||
    (isNew && draft.content !== "");
  const pending = create.isPending || update.isPending;
  const leaving = useRef(false);
  const scopeMissing = isNew && draft.projectId === null && !me?.is_admin;
  // A new template's first upload decides where its files live until it is
  // saved (later uploads go there too); create copies the linked ones into
  // the scope chosen by then.
  const [uploadProject, setUploadProject] = useState<number | null>(null);
  const linksFiles = (d: Draft) =>
    uploadProject !== null && attachmentNames(d.content, TEMPLATES_DIR).length > 0;
  const workspaceFiles = isNew && draft.projectId === null && linksFiles(draft);

  function save() {
    const d = draftRef.current;
    if (readOnly || pending) return;
    if (d.name.trim() === "") {
      toast.error("Give the template a name.");
      return;
    }
    if (isNew) {
      if (d.projectId === null && !me?.is_admin) {
        toast.error("Choose a project for the template.");
        return;
      }
      if (d.projectId === null && linksFiles(d)) {
        toast.error(WORKSPACE_FILES);
        return;
      }
      create.mutate(
        {
          project_id: d.projectId,
          name: d.name.trim(),
          type: d.type,
          content: d.content,
          ...(uploadProject !== null && uploadProject !== d.projectId
            ? { attachments_from: uploadProject }
            : {}),
        },
        {
          onSuccess: (t) => {
            leaving.current = true;
            toast.success(`Saved template “${t.name}”`);
            void navigate({
              to: "/templates/$templateId",
              params: { templateId: String(t.id) },
              replace: true,
            });
          },
          onError: (err) => toast.error(apiErrorMessage(err, "Could not save the template.")),
        },
      );
      return;
    }
    const moved = d.projectId !== saved.projectId;
    update.mutate(
      {
        id: template.id,
        name: d.name.trim(),
        type: d.type,
        content: d.content,
        ...(moved ? { project_id: d.projectId } : {}),
      },
      {
        onSuccess: (t) => {
          const now: Draft = {
            name: t.name,
            projectId: t.project_id,
            type: t.type,
            content: t.content ?? d.content,
          };
          setSaved(now);
          // Keep typing that happened while the request was in flight.
          setDraft((cur) => (cur === d ? now : cur));
          toast.success(
            moved
              ? `Template moved to ${t.project_id === null ? "the workspace" : t.project_name}`
              : "Template saved",
          );
        },
        onError: (err) => toast.error(apiErrorMessage(err, "Could not save the template.")),
      },
    );
  }

  // The save shortcut outside Monaco (Monaco handles it itself while focused).
  useShortcut(
    useShortcuts().save,
    (e) => {
      e.preventDefault();
      save();
    },
    { repeat: true },
  );

  useEffect(() => {
    if (!dirty) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [dirty]);

  const showPreview = view.preview;
  const showEditor = !showPreview || wide;
  const setPreview = view.setPreview;
  const format = (a: FormatAction) => handle.current?.format(a);
  const fontSize = prefs?.note_text_size ?? 16;
  const syntaxTheme = prefs?.syntax_theme ?? DEFAULT_SYNTAX_THEME;

  const scopeValue = draft.projectId === null ? WORKSPACE : String(draft.projectId);
  const scopeName = template && template.project_id !== null ? template.project_name : "Workspace";
  // Scope choices: the workspace for admins, the writable projects, and the
  // current project even when it is not listed (yet), so the select shows it.
  const scopeOptions = writable.map((p) => ({ id: p.id, name: p.name }));
  if (
    template &&
    template.project_id !== null &&
    !scopeOptions.some((p) => p.id === template.project_id)
  ) {
    scopeOptions.unshift({ id: template.project_id, name: template.project_name });
  }
  const showWorkspace = me?.is_admin ?? false;

  // The content's attachment links are written for the saved scope (a move
  // copies the files on save); a new template's for the project its first
  // upload went into, else the chosen scope (create copies them).
  const scopeProject = isNew ? draft.projectId : saved.projectId;
  const linkProject = isNew ? (uploadProject ?? draft.projectId) : saved.projectId;
  const linkRef = useRef(linkProject);
  linkRef.current = linkProject;
  const maxUploadMB = config?.max_upload_mb;
  const uploadFile = async (file: File): Promise<string | null> => {
    const projectId = linkRef.current;
    if (projectId === null) {
      toast.error(NO_FILES);
      return null;
    }
    if (maxUploadMB && file.size > maxUploadMB * 1024 * 1024) {
      toast.error(`${file.name} is larger than ${maxUploadMB} MB.`);
      return null;
    }
    try {
      const a = await uploadAttachment(projectId, file);
      if (isNew) setUploadProject((p) => p ?? projectId);
      return uploadMarkdown(a.name, a.mime_type, relativeFromDir(TEMPLATES_DIR, a.path));
    } catch (err) {
      toast.error(apiErrorMessage(err, `Could not upload ${file.name}.`));
      return null;
    }
  };
  const canUpload = !readOnly && scopeProject !== null;

  return (
    <div
      className={cn(
        "flex h-full min-h-0 flex-col bg-background",
        view.fullscreen && "fixed inset-0 z-50",
      )}
    >
      <PageTitle>{draft.name.trim() || "New template"}</PageTitle>
      <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2 md:px-4">
        <label htmlFor={nameId} className="sr-only">
          Template name
        </label>
        <Input
          id={nameId}
          value={draft.name}
          onChange={(e) => setDraft({ ...draftRef.current, name: e.target.value })}
          placeholder="Template name"
          maxLength={200}
          readOnly={readOnly}
          className="h-9 min-w-40 flex-1 font-semibold text-base md:text-base"
        />
        <span id={scopeId} className="sr-only">
          Scope
        </span>
        {!readOnly ? (
          <Select
            value={draft.projectId === null && !showWorkspace ? "" : scopeValue}
            onValueChange={(v) => {
              scopeTouched.current = true;
              setDraft({ ...draftRef.current, projectId: v === WORKSPACE ? null : Number(v) });
            }}
          >
            <SelectTrigger className="h-9 w-48" aria-labelledby={scopeId}>
              <SelectValue placeholder="Choose a project" />
            </SelectTrigger>
            <SelectContent>
              {showWorkspace && <SelectItem value={WORKSPACE}>Workspace (everyone)</SelectItem>}
              {scopeOptions.map((p) => (
                <SelectItem key={p.id} value={String(p.id)}>
                  {p.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : (
          <span className="text-muted-foreground text-sm" title="Scope">
            {scopeName}
          </span>
        )}
        <span id={typeId} className="sr-only">
          Type
        </span>
        <DocTypeSelect
          value={draft.type}
          labelledBy={typeId}
          disabled={readOnly}
          className="h-9 w-auto"
          onChange={(type) => {
            const d = draftRef.current;
            const content = isStarterOrEmpty(d.content) ? starterContent(type) : d.content;
            setDraft({ ...d, type, content });
          }}
        />
        <div className="flex items-center gap-1">
          {!isNew && template.can_manage && (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => setConfirmDelete(true)}
              title="Delete the template"
            >
              <Trash2Icon /> Delete
            </Button>
          )}
          {!readOnly && (
            <Button
              type="button"
              size="sm"
              onClick={save}
              disabled={pending || scopeMissing}
              title="Save the template (Ctrl/Cmd+S)"
            >
              <SaveIcon /> {pending ? "Saving…" : "Save"}
            </Button>
          )}
        </div>
      </div>
      {workspaceFiles && (
        <p role="alert" className="flex items-center gap-2 border-b px-3 py-2 text-sm md:px-4">
          <TriangleAlertIcon className="size-4 shrink-0 text-destructive" />
          <span>{WORKSPACE_FILES}</span>
        </p>
      )}
      <p className="border-b px-3 py-1.5 text-muted-foreground text-xs md:px-4">
        Placeholders filled when a note is created from this template:{" "}
        {PLACEHOLDERS.map((p, i) => (
          <span key={p}>
            {i > 0 && ", "}
            <code className="rounded bg-muted px-1">{`{{${p}}}`}</code>
          </span>
        ))}
        . Date and time use each user's format.
      </p>
      <input
        ref={fileInput}
        type="file"
        multiple
        hidden
        accept={config?.allowed_upload_types.join(",")}
        onChange={(e) => {
          const files = [...(e.target.files ?? [])];
          e.target.value = ""; // the same file can be picked again
          handle.current?.upload(files);
        }}
      />
      <Toolbar
        onAction={format}
        onAttach={readOnly ? undefined : () => fileInput.current?.click()}
        attachDisabled={readOnly || canUpload ? undefined : NO_FILES}
        onEmbed={(url) => handle.current?.insertParagraph(url)}
        disabled={readOnly || !showEditor}
        end={
          <>
            {wide ? (
              <IconButton
                label={showPreview ? "Hide preview" : "Show preview"}
                pressed={showPreview}
                onClick={() => setPreview(!showPreview)}
              >
                <ColumnsIcon />
              </IconButton>
            ) : (
              <IconButton
                label={showPreview ? "Edit" : "Preview"}
                onClick={() => setPreview(!showPreview)}
              >
                {showPreview ? <PencilIcon /> : <EyeIcon />}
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
                onChange={(content) => setDraft({ ...draftRef.current, content })}
                readOnly={readOnly}
                fontSize={editorTextSize(prefs)}
                lineNumbers={prefs?.editor_line_numbers}
                wordWrap={prefs?.editor_word_wrap}
                syntaxTheme={syntaxTheme}
                dark={resolvedTheme === "dark"}
                handleRef={handle}
                uploadFile={canUpload ? uploadFile : undefined}
                onSave={save}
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
              source={draft.content}
              projectId={linkProject}
              dir={linkProject === null ? "" : TEMPLATES_DIR}
              docType={draft.type}
              emojis={emojis}
              embeds={embeds}
              syntaxTheme={syntaxTheme}
              fontSize={fontSize}
              font={noteFont(prefs?.note_font)}
            />
          </Suspense>
        )}
      </div>
      <div className="flex min-h-8 items-center gap-x-3 border-t px-3 py-1 text-muted-foreground text-xs md:px-4">
        {template ? (
          <span>
            Template · last modified {formatDateTime(template.updated_at, prefs)}
            {template.updated_by && ` · by ${template.updated_by.username}`}
          </span>
        ) : (
          <span>New template · not saved yet</span>
        )}
        {readOnly && <span className="ml-auto">Read-only</span>}
        <SelectionCount store={selection} className={readOnly ? undefined : "ml-auto"} />
      </div>

      <LeaveGuard
        shouldBlock={(next, current) => dirty && !leaving.current && !pending && next !== current}
      />
      <AlertDialog open={confirmDelete} onOpenChange={setConfirmDelete}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete template “{template?.name}”?</AlertDialogTitle>
            <AlertDialogDescription>
              Notes created from it stay as they are. This cannot be undone.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={del.isPending}
              onClick={(e) => {
                e.preventDefault();
                if (!template) return;
                del.mutate(template.id, {
                  onSuccess: () => {
                    leaving.current = true;
                    setConfirmDelete(false);
                    toast.success(`Deleted template “${template.name}”`);
                    void navigate({ to: "/", replace: true });
                  },
                  onError: (err) => {
                    setConfirmDelete(false);
                    toast.error(apiErrorMessage(err, "Could not delete the template."));
                  },
                });
              }}
            >
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
