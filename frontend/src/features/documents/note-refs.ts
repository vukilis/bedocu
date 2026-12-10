// What a note needs to render and write links to other notes and @mentions:
// its directory under notes/, the users it can mention, and the "@"
// autocomplete items. Shared by the read view and the editor.
import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useMemo } from "react";
import { noteDir } from "@/features/editor/links";
import { type MentionNote, mentionSuggestions } from "@/features/editor/mentions";
import { useMe } from "@/lib/api/auth";
import { queryKeys } from "@/lib/api/keys";
import { projectDocumentsQueryOptions, useProjects } from "@/lib/api/projects";
import { projectMembersQueryOptions, useProjectMembers } from "@/lib/api/refs";
import type { DocumentSummary, Project } from "@/lib/api/types";

/** The note file of a document under notes/ ("ideas/api/plan.md"). */
export function notePath(projectSlug: string, d: Pick<DocumentSummary, "folder" | "slug">) {
  return `${noteDir(projectSlug, d.folder)}/${d.slug}.md`;
}

/**
 * Link and mention context of a note in projectId/folder (the location its
 * content's relative links are written for). selfId is left out of the note
 * suggestions. dir is undefined until the projects are loaded.
 */
export function useNoteRefs(projectId: number | null, folder: string, selfId?: number) {
  const qc = useQueryClient();
  const projects = useProjects().data;
  const project = projects?.find((c) => c.id === projectId);
  const readable = project?.can_read ?? false;
  const members = useProjectMembers(projectId, readable).data;
  const me = useMe().data?.username.toLowerCase();

  const dir = project ? noteDir(project.slug, folder) : undefined;
  const mentions = useMemo(
    () => new Set((members ?? []).map((m) => m.username.toLowerCase())),
    [members],
  );

  const suggestions = useCallback(async () => {
    if (!dir || projectId === null) return [];
    const cats = qc.getQueryData<Project[]>(queryKeys.projects) ?? [];
    const [users, ...lists] = await Promise.all([
      readable ? qc.ensureQueryData(projectMembersQueryOptions(projectId)) : [],
      ...cats.map((c) => qc.ensureQueryData(projectDocumentsQueryOptions(c.id)).catch(() => [])),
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
  }, [qc, dir, projectId, readable, selfId]);

  return { dir, mentions, me, suggestions };
}
