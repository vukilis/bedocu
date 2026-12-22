import {
  type QueryClient,
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { tagNames } from "@/features/tags/parse";
import { api, isApiError } from "./client";
import { queryKeys } from "./keys";
import { LOCK_TOKEN_HEADER, lockHolder } from "./locks";
import type {
  CreateDocumentRequest,
  Document,
  DocumentSummary,
  MoveDocumentRequest,
  UpdateDocumentRequest,
} from "./types";

export function documentQueryOptions(id: number) {
  return queryOptions({
    queryKey: queryKeys.document(id),
    queryFn: ({ signal }) => api.get<Document>(`documents/${id}`, { signal }),
  });
}

export function useDocument(id: number) {
  return useQuery(documentQueryOptions(id));
}

/**
 * GET /documents/resolve?path=: the note a readable /docs/... path names,
 * also an old path from before a rename or move. 404 if unknown or hidden.
 */
export function useResolveDocumentPath(splat: string, enabled: boolean) {
  return useQuery({
    queryKey: queryKeys.documentPath(splat),
    queryFn: ({ signal }) =>
      api.get<{ id: number }>(`documents/resolve?${new URLSearchParams({ path: splat })}`, {
        signal,
      }),
    enabled,
    retry: false,
  });
}

function toSummary(d: Document): DocumentSummary {
  return {
    id: d.id,
    type: d.type,
    project_id: d.project_id,
    collection_id: d.collection_id,
    folder: d.folder,
    dir: d.dir,
    title: d.title,
    slug: d.slug,
    version: d.version,
    updated_at: d.updated_at,
    updated_by: d.updated_by,
    can_write: d.can_write,
  };
}

/** Patches a document's summary in its project list without a refetch. */
function patchSummary(qc: QueryClient, d: Document) {
  qc.setQueryData<DocumentSummary[]>(queryKeys.projectDocuments(d.project_id), (old) =>
    old?.map((s) => (s.id === d.id ? toSummary(d) : s)),
  );
}

export function useCreateDocument() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: CreateDocumentRequest) => api.post<Document>("documents", body),
    onSuccess: (doc) => {
      qc.setQueryData(queryKeys.document(doc.id), doc);
      void qc.invalidateQueries({ queryKey: queryKeys.projectDocuments(doc.project_id) });
      void qc.invalidateQueries({ queryKey: queryKeys.projects }); // document_count
      void qc.invalidateQueries({ queryKey: queryKeys.tagsAll });
    },
  });
}

/**
 * POST /documents/{id}/duplicate: a copy of the saved note in the same
 * location ("<title> (copy)"). Needs write access at the note's location.
 */
export function useDuplicateDocument() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.post<Document>(`documents/${id}/duplicate`),
    onSuccess: (doc) => {
      qc.setQueryData(queryKeys.document(doc.id), doc);
      void qc.invalidateQueries({ queryKey: queryKeys.projectDocuments(doc.project_id) });
      void qc.invalidateQueries({ queryKey: queryKeys.projects }); // document_count
      void qc.invalidateQueries({ queryKey: queryKeys.tagsAll });
    },
  });
}

export interface UpdateDocumentVars extends UpdateDocumentRequest {
  id: number;
  /** The version the edit is based on (sent as If-Match). */
  version: number;
  /** Autosave: the server only snapshots a version if the last one is older than notes.version_interval. */
  autosave?: boolean;
  /** The editor's edit-lock token (X-Lock-Token); a save while another editor holds the lock is 423. */
  lockToken?: string;
}

export function useUpdateDocument() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, version, autosave, lockToken, ...body }: UpdateDocumentVars) =>
      api.put<Document>(`documents/${id}${autosave ? "?autosave=1" : ""}`, body, {
        headers: {
          "If-Match": String(version),
          ...(lockToken ? { [LOCK_TOKEN_HEADER]: lockToken } : {}),
        },
      }),
    onSuccess: (doc) => {
      const prev = qc.getQueryData<Document>(queryKeys.document(doc.id));
      qc.setQueryData(queryKeys.document(doc.id), doc);
      if (tagsChanged(prev, doc)) void qc.invalidateQueries({ queryKey: queryKeys.tagsAll });
      if (!prev || prev.project_id !== doc.project_id) {
        // Moved (or unknown origin): both lists and the counts change.
        void qc.invalidateQueries({ queryKey: queryKeys.projectDocumentsAll });
        void qc.invalidateQueries({ queryKey: queryKeys.projects });
      } else if (prev.title !== doc.title) {
        // Sort order by title may change.
        void qc.invalidateQueries({ queryKey: queryKeys.projectDocuments(doc.project_id) });
      } else {
        patchSummary(qc, doc);
      }
    },
  });
}

/**
 * Whether a save changed what the tag lists show: the note's tags, its title
 * (the lists sort by it) or its place (counts per project). Autosaves that
 * only edit text leave the tag queries alone.
 */
function tagsChanged(prev: Document | undefined, doc: Document): boolean {
  if (!prev) return true;
  if (prev.title !== doc.title || prev.project_id !== doc.project_id || prev.type !== doc.type) {
    return true;
  }
  if (prev.content === doc.content) return false;
  const a = tagNames(prev.content);
  const b = tagNames(doc.content);
  return a.length !== b.length || a.some((t, i) => t !== b[i]);
}

export interface MoveDocumentVars extends MoveDocumentRequest {
  id: number;
  /** The version the move is based on (sent as If-Match). */
  version: number;
}

/**
 * Moves a document to another project/folder without sending its content
 * (sidebar drag and drop). A stale version (e.g. an autosave landed after the
 * list was fetched) is retried once at the current version: the move only
 * changes the note's place, so it can't overwrite anyone's edit.
 */
export function useMoveDocument() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, version, ...body }: MoveDocumentVars) => {
      const send = (v: number) =>
        api.post<Document>(`documents/${id}/move`, body, {
          headers: { "If-Match": String(v) },
        });
      try {
        return await send(version);
      } catch (err) {
        const cur = conflictCurrent(err);
        if (!cur) throw err;
        return send(cur.version);
      }
    },
    onSuccess: (doc) => {
      qc.setQueryData(queryKeys.document(doc.id), doc);
      void qc.invalidateQueries({ queryKey: queryKeys.projectDocumentsAll });
      void qc.invalidateQueries({ queryKey: queryKeys.projects }); // document_count
      void qc.invalidateQueries({ queryKey: queryKeys.tagsAll }); // per-project counts, rows
    },
    onError: (err, vars) => {
      // Someone is editing it (423): the sidebar list learns who, and locks the row.
      const holder = lockHolder(err);
      if (holder) {
        void qc.invalidateQueries({ queryKey: queryKeys.projectDocumentsAll });
        qc.setQueryData(queryKeys.documentLock(vars.id), { lock: holder });
      }
    },
  });
}

export function useArchiveDocument() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (doc: Pick<DocumentSummary, "id" | "project_id">) =>
      api.delete<void>(`documents/${doc.id}`),
    onSuccess: (_data, doc) => {
      qc.removeQueries({ queryKey: queryKeys.document(doc.id) });
      void qc.invalidateQueries({ queryKey: queryKeys.projectDocuments(doc.project_id) });
      void qc.invalidateQueries({ queryKey: queryKeys.projects });
      void qc.invalidateQueries({ queryKey: queryKeys.tagsAll });
    },
  });
}

/** The document's summary from a 403 view_only error (view-only project), or null for any other error. */
export function viewOnlyDocument(error: unknown): DocumentSummary | null {
  if (!isApiError(error) || error.code !== "view_only") return null;
  const body = error.body;
  if (typeof body === "object" && body !== null && "document" in body) {
    return body.document as DocumentSummary;
  }
  return null;
}

/**
 * The server's message for a 422 content_blocked error (it names the matched
 * text), or null for any other error.
 */
export function contentBlockedMessage(error: unknown): string | null {
  if (!isApiError(error) || error.code !== "content_blocked") return null;
  return error.message || "The note contains text that is not allowed here.";
}

/** The server's current document from a 409 version_conflict error, or null for any other error. */
export function conflictCurrent(error: unknown): Document | null {
  if (!isApiError(error) || error.code !== "version_conflict") return null;
  const body = error.body;
  if (typeof body === "object" && body !== null && "current" in body) {
    return body.current as Document;
  }
  return null;
}
