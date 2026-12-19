// Custom emojis (v2.3.0): admins upload images that :name: renders as in
// notes. Everyone logged in can list them.
import {
  type QueryClient,
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { useMemo } from "react";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { AdminEmoji, CustomEmoji, EmojiImportResult } from "./types";

/** A valid emoji name (Go: the same pattern in the emoji handler). */
/** Emoji names as on the server: [a-z0-9_+-]{1,32}, not only digits. */
export const EMOJI_NAME_RE = /^(?!\d+$)[a-z0-9_+-]{1,32}$/;

/** Image types the server accepts for an emoji upload. */
export const EMOJI_ACCEPT = "image/png,image/jpeg,image/gif,image/webp";

export const emojisQueryOptions = queryOptions({
  queryKey: queryKeys.emojis,
  queryFn: async ({ signal }) =>
    (await api.get<{ items: CustomEmoji[] }>("emojis", { signal })).items,
  // Emojis change rarely (admin uploads invalidate this query).
  staleTime: 10 * 60_000,
});

/** Custom emojis, sorted by name. */
export function useEmojis(opts?: { enabled?: boolean }) {
  return useQuery({ ...emojisQueryOptions, enabled: opts?.enabled ?? true });
}

/** name → image URL, for the Markdown renderer. */
export function emojiMap(emojis: readonly CustomEmoji[] | undefined): Map<string, string> {
  return new Map((emojis ?? []).map((e) => [e.name, e.url]));
}

/** The custom emojis as a name → URL map (stable while the list is unchanged). */
export function useEmojiMap(): ReadonlyMap<string, string> {
  const { data } = useEmojis();
  return useMemo(() => emojiMap(data), [data]);
}

export function useUploadEmoji() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ name, file }: { name: string; file: File }) => {
      const form = new FormData();
      form.append("file", file);
      return api.post<CustomEmoji>(`admin/emojis?name=${encodeURIComponent(name)}`, form);
    },
    onSuccess: () => invalidateEmojis(qc),
  });
}

export function useDeleteEmoji() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.delete<void>(`admin/emojis/${id}`),
    onSuccess: () => invalidateEmojis(qc),
  });
}

function invalidateEmojis(qc: QueryClient) {
  return Promise.all([
    qc.invalidateQueries({ queryKey: queryKeys.emojis }),
    qc.invalidateQueries({ queryKey: queryKeys.adminEmojis }),
  ]);
}

/** Admin: every emoji with the number of notes that use it. */
export function useAdminEmojis() {
  return useQuery({
    queryKey: queryKeys.adminEmojis,
    queryFn: async ({ signal }) =>
      (await api.get<{ items: AdminEmoji[] }>("admin/emojis", { signal })).items,
  });
}

/** Admin: rename an emoji (notes keep the old :name: text). */
export function useRenameEmoji() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, name }: { id: number; name: string }) =>
      api.patch<CustomEmoji>(`admin/emojis/${id}`, { name }),
    onSuccess: () => invalidateEmojis(qc),
  });
}

/** Admin: import every image of a zip as an emoji named after its file. */
export function useImportEmojis() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (zip: File) => api.post<EmojiImportResult>("admin/emojis/import", zip),
    onSuccess: () => invalidateEmojis(qc),
  });
}
