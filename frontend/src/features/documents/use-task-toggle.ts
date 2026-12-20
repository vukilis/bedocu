import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useRef, useState } from "react";
import { toast } from "sonner";
import { isApiError } from "@/lib/api/client";
import { useUpdateDocument } from "@/lib/api/documents";
import { apiErrorMessage } from "@/lib/api/errors";
import { queryKeys } from "@/lib/api/keys";
import { lockHolder } from "@/lib/api/locks";
import type { Document } from "@/lib/api/types";
import { toggleTaskLine } from "./tasks";

/**
 * Clickable task checkboxes in the read view: a click flips that one source
 * line and saves the note like an editor-less autosave (PUT with If-Match, no
 * lock token, ?autosave=1 so it follows the version snapshot rule). The cache
 * is updated optimistically; a conflict (409) or another user's edit lock
 * (423) restores the note from the server and says why.
 */
export function useTaskToggle(doc: Document) {
  const qc = useQueryClient();
  const { mutate } = useUpdateDocument();
  const [busy, setBusy] = useState(false);
  const inFlight = useRef(false);
  const id = doc.id;

  const toggle = useCallback(
    (line: number): boolean => {
      if (inFlight.current) return false;
      const key = queryKeys.document(id);
      const cur = qc.getQueryData<Document>(key);
      if (!cur) return false;
      const content = toggleTaskLine(cur.content, line);
      if (content === null) {
        // The page is out of step with the note: show the current one.
        void qc.invalidateQueries({ queryKey: key });
        return false;
      }
      inFlight.current = true;
      setBusy(true);
      qc.setQueryData<Document>(key, { ...cur, content });
      mutate(
        {
          id,
          version: cur.version,
          autosave: true,
          title: cur.title,
          project_id: cur.project_id,
          content,
        },
        {
          onError: (err) => {
            qc.setQueryData<Document>(key, (d) => (d?.version === cur.version ? cur : d));
            void qc.invalidateQueries({ queryKey: key });
            const holder = lockHolder(err);
            if (holder) {
              toast.error(`${holder.user.username} is editing this note. Try again later.`);
            } else if (isApiError(err) && err.status === 409) {
              toast.error("This note was changed meanwhile. The latest version is shown now.");
            } else {
              toast.error(apiErrorMessage(err, "Could not save the task."));
            }
          },
          onSettled: () => {
            inFlight.current = false;
            setBusy(false);
          },
        },
      );
      return true;
    },
    [qc, mutate, id],
  );

  return { toggle, busy };
}
