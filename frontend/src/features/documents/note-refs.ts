// What a note needs to render and write links to other notes and @mentions:
// its directory under notes/, the users it can mention, and the "@"
// autocomplete items. Shared by the read view and the editor.
import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useMemo } from "react";
import { noteDir } from "@/features/editor/links";
import { type MentionNote, mentionSuggestions } from "@/features/editor/mentions";
import { useMe } from "@/lib/api/auth";
import { categoryDocumentsQueryOptions, useCategories } from "@/lib/api/categories";
import { queryKeys } from "@/lib/api/keys";
import { categoryMembersQueryOptions, useCategoryMembers } from "@/lib/api/refs";
import type { Category, DocumentSummary } from "@/lib/api/types";

/** The note file of a document under notes/ ("ideas/api/plan.md"). */
export function notePath(categorySlug: string, d: Pick<DocumentSummary, "folder" | "slug">) {
  return `${noteDir(categorySlug, d.folder)}/${d.slug}.md`;
}

/**
 * Link and mention context of a note in categoryId/folder (the location its
 * content's relative links are written for). selfId is left out of the note
 * suggestions. dir is undefined until the categories are loaded.
 */
export function useNoteRefs(categoryId: number | null, folder: string, selfId?: number) {
  const qc = useQueryClient();
  const categories = useCategories().data;
  const category = categories?.find((c) => c.id === categoryId);
  const readable = category?.can_read ?? false;
  const members = useCategoryMembers(categoryId, readable).data;
  const me = useMe().data?.username.toLowerCase();

  const dir = category ? noteDir(category.slug, folder) : undefined;
  const mentions = useMemo(
    () => new Set((members ?? []).map((m) => m.username.toLowerCase())),
    [members],
  );

  const suggestions = useCallback(async () => {
    if (!dir || categoryId === null) return [];
    const cats = qc.getQueryData<Category[]>(queryKeys.categories) ?? [];
    const [users, ...lists] = await Promise.all([
      readable ? qc.ensureQueryData(categoryMembersQueryOptions(categoryId)) : [],
      ...cats.map((c) => qc.ensureQueryData(categoryDocumentsQueryOptions(c.id)).catch(() => [])),
    ]);
    const notes: MentionNote[] = [];
    cats.forEach((c, i) => {
      for (const d of lists[i] ?? []) {
        if (d.id === selfId) continue;
        notes.push({
          title: d.title,
          path: notePath(c.slug, d),
          where: d.folder ? `${c.name} / ${d.folder}` : c.name,
        });
      }
    });
    return mentionSuggestions(users, notes, dir);
  }, [qc, dir, categoryId, readable, selfId]);

  return { dir, mentions, me, suggestions };
}
