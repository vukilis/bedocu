// What a note needs to render and write links to other notes and @mentions:
// its directory under notes/, the users it can mention, and the "@"
// autocomplete items. Shared by the read view and the editor.
import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useMemo } from "react";
import { noteDir } from "@/features/editor/links";
import { type MentionNote, mentionSuggestions } from "@/features/editor/mentions";
import { useMe } from "@/lib/api/auth";
import { collectionsQueryOptions } from "@/lib/api/collections";
import { queryKeys } from "@/lib/api/keys";
import { projectDocumentsQueryOptions, useProjects } from "@/lib/api/projects";
import { projectMembersQueryOptions, useProjectMembers } from "@/lib/api/refs";
import type { Collection, DocumentSummary, Project } from "@/lib/api/types";
import { locationLabel } from "@/lib/location-label";

/** The note file of a document under notes/ ("ideas/api/plan.md"). */
export function notePath(projectSlug: string, d: Pick<DocumentSummary, "dir" | "slug">) {
  return `${noteDir(projectSlug, d.dir)}/${d.slug}.md`;
}

/**
 * Link and mention context of a note in projectId/dir (dir relative to the
 * project, collection included: the location its
 * content's relative links are written for). selfId is left out of the note
 * suggestions. linkDir, if given, is the notes/-relative dir its note links
 * are written from instead (a note from a workspace template). The returned
 * dir is undefined until the projects are loaded.
 */
export function useNoteRefs(
  projectId: number | null,
  dir: string,
  selfId?: number,
  linkDir?: string,
) {
  const qc = useQueryClient();
  const projects = useProjects().data;
  const project = projects?.find((c) => c.id === projectId);
  const readable = project?.can_read_any ?? false;
  const members = useProjectMembers(projectId, readable).data;
  const me = useMe().data?.username.toLowerCase();

  const base = linkDir ?? (project ? noteDir(project.slug, dir) : undefined);
  const mentions = useMemo(
    () => new Set((members ?? []).map((m) => m.username.toLowerCase())),
    [members],
  );

  const suggestions = useCallback(async () => {
    if (!base || projectId === null) return [];
    const cats = qc.getQueryData<Project[]>(queryKeys.projects) ?? [];
    const [users, lists, colls] = await Promise.all([
      readable ? qc.ensureQueryData(projectMembersQueryOptions(projectId)) : [],
      Promise.all(
        cats.map((c) => qc.ensureQueryData(projectDocumentsQueryOptions(c.id)).catch(() => [])),
      ),
      Promise.all(
        cats.map((c) =>
          qc.ensureQueryData(collectionsQueryOptions(c.id)).catch((): Collection[] => []),
        ),
      ),
    ]);
    const notes: MentionNote[] = [];
    cats.forEach((c, i) => {
      for (const d of lists[i] ?? []) {
        if (d.id === selfId) continue;
        const coll = colls[i]?.find((x) => x.id === d.collection_id);
        notes.push({
          title: d.title,
          path: notePath(c.slug, d),
          // Unknown collection (list failed): fall back to the slug path.
          where: coll
            ? locationLabel({ projectName: c.name, collectionName: coll.name, folder: d.folder })
            : locationLabel({ projectName: c.name, folder: d.dir }),
        });
      }
    });
    return mentionSuggestions(users, notes, base);
  }, [qc, base, projectId, readable, selfId]);

  return { dir: base, mentions, me, suggestions };
}
