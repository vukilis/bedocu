import { api } from "./client";
import type { Attachment } from "./types";

/** Uploads one file into a category's _attachments/ (optionally linked to a document). */
export function uploadAttachment(
  categoryId: number,
  file: File,
  documentId?: number,
): Promise<Attachment> {
  const form = new FormData();
  form.append("file", file, file.name);
  const qs = documentId ? `?document_id=${documentId}` : "";
  return api.post<Attachment>(`categories/${categoryId}/attachments${qs}`, form);
}
