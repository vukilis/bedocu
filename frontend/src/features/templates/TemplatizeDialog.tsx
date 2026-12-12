import { useNavigate } from "@tanstack/react-router";
import { type FormEvent, useId, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { rebaseAttachmentLinks } from "@/features/editor/links";
import { useMe } from "@/lib/api/auth";
import { apiErrorMessage } from "@/lib/api/errors";
import { useProjects } from "@/lib/api/projects";
import { useCreateTemplate } from "@/lib/api/templates";
import type { Document } from "@/lib/api/types";

const WORKSPACE = "workspace";

/**
 * "Templatize": saves a note's current content and type as a template of
 * its project (admins may choose a workspace template instead).
 */
export function TemplatizeDialog({
  open,
  onOpenChange,
  doc,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  doc: Pick<Document, "title" | "content" | "type" | "project_id" | "collection_id" | "dir">;
}) {
  const navigate = useNavigate();
  const nameId = useId();
  const scopeId = useId();
  const isAdmin = useMe().data?.is_admin ?? false;
  const project = useProjects().data?.find((p) => p.id === doc.project_id);
  const create = useCreateTemplate();
  const [name, setName] = useState(doc.title.trim() || "Untitled");
  const [scope, setScope] = useState(String(doc.project_id));
  const [error, setError] = useState("");

  function submit(e: FormEvent) {
    e.preventDefault();
    if (name.trim() === "") {
      setError("Give the template a name.");
      return;
    }
    create.mutate(
      {
        project_id: scope === WORKSPACE ? null : doc.project_id,
        name: name.trim(),
        type: doc.type,
        // The server checks write in the note's collection too.
        collection_id: doc.collection_id,
        // Attachment links are relative to the file: rebase them for
        // <project>/_templates/ (a workspace template has no attachments).
        content:
          scope === WORKSPACE
            ? doc.content
            : rebaseAttachmentLinks(doc.content, doc.dir, "_templates"),
      },
      {
        onSuccess: (t) => {
          onOpenChange(false);
          toast.success(`Saved as template “${t.name}”`, {
            action: {
              label: "Edit",
              onClick: () =>
                void navigate({
                  to: "/templates/$templateId",
                  params: { templateId: String(t.id) },
                }),
            },
          });
        },
        onError: (err) => setError(apiErrorMessage(err, "Could not create the template.")),
      },
    );
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <form onSubmit={submit} className="flex flex-col gap-4">
          <DialogHeader>
            <DialogTitle>Save as template</DialogTitle>
            <DialogDescription>
              New notes can start from this note's current content and type. Placeholders such as{" "}
              <code>{"{{date}}"}</code> are filled in when a note is created.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={nameId}>Name</Label>
            <Input
              id={nameId}
              value={name}
              onChange={(e) => setName(e.target.value)}
              maxLength={200}
              autoFocus
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={scopeId}>Available in</Label>
            {isAdmin ? (
              <Select value={scope} onValueChange={setScope}>
                <SelectTrigger id={scopeId} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={String(doc.project_id)}>
                    {project?.name ?? "This project"}
                  </SelectItem>
                  <SelectItem value={WORKSPACE}>Workspace (everyone)</SelectItem>
                </SelectContent>
              </Select>
            ) : (
              <p id={scopeId} className="text-sm">
                {project?.name ?? "This project"}
              </p>
            )}
          </div>
          {error && (
            <p role="alert" className="text-destructive text-sm">
              {error}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" disabled={create.isPending}>
              {create.isPending ? "Saving…" : "Save template"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
