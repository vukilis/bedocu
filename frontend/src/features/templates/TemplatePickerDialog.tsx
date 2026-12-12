import { useNavigate } from "@tanstack/react-router";
import { type KeyboardEvent, useEffect, useId, useRef, useState } from "react";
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
import { Skeleton } from "@/components/ui/skeleton";
import { DocTypeIcon } from "@/features/documents/DocTypeBadge";
import { apiErrorMessage } from "@/lib/api/errors";
import { templatesFor, useTemplates } from "@/lib/api/templates";
import type { Template } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { filterTemplates } from "./filter";

/** Where the new note goes (as /new's search). */
export interface NewNoteLocation {
  project?: number;
  collection?: number;
  folder?: string;
}

/**
 * "New from template…": pick a template, then open /new with it at
 * location. The search box (focused on open) filters by template and
 * project name; arrow keys move the selection, Enter creates the note and
 * Escape closes the dialog. With a project in location only workspace templates and that
 * project's are offered; without one, every usable template (a project
 * template then preselects its own project).
 */
export function TemplatePickerDialog({
  open,
  onOpenChange,
  location = {},
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  location?: NewNoteLocation;
}) {
  const navigate = useNavigate();
  const templates = useTemplates();
  const listId = useId();
  const searchId = useId();
  const [query, setQuery] = useState("");
  const [picked, setPicked] = useState<number | null>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const all =
    location.project === undefined
      ? (templates.data ?? [])
      : templatesFor(templates.data, location.project);
  const list = filterTemplates(all, query);
  // The selection follows the filter: the first match unless the picked one is still shown.
  const chosen = list.find((t) => t.id === picked) ?? list[0];

  // Keep the selected option in view while arrowing through a long list.
  useEffect(() => {
    if (!chosen) return;
    listRef.current
      ?.querySelector(`[data-id="${chosen.id}"]`)
      ?.scrollIntoView({ block: "nearest" });
  }, [chosen]);

  function start(t: Template) {
    onOpenChange(false);
    const search =
      location.project === undefined && t.project_id !== null
        ? { project: t.project_id, template: t.id }
        : { ...location, template: t.id };
    void navigate({ to: "/new", search });
  }

  function onKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (e.nativeEvent.isComposing) return;
    const i = chosen ? list.indexOf(chosen) : -1;
    const move = (to: number) => {
      e.preventDefault();
      const t = list[Math.max(0, Math.min(list.length - 1, to))];
      if (t) setPicked(t.id);
    };
    switch (e.key) {
      case "ArrowDown":
        move(i + 1);
        break;
      case "ArrowUp":
        move(i - 1);
        break;
      case "Home":
        if (e.ctrlKey) move(0);
        break;
      case "End":
        if (e.ctrlKey) move(list.length - 1);
        break;
      case "Enter":
        e.preventDefault();
        if (chosen) start(chosen);
        break;
    }
  }

  const optionId = (t: Template) => `${listId}-${t.id}`;
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>New note from template</DialogTitle>
          <DialogDescription>
            The note starts with the template's content and type; you can still change both.
          </DialogDescription>
        </DialogHeader>
        {templates.isPending ? (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-8" />
            <Skeleton className="h-8" />
          </div>
        ) : templates.isError ? (
          <p role="alert" className="text-destructive text-sm">
            {apiErrorMessage(templates.error, "Could not load the templates.")}
          </p>
        ) : all.length === 0 ? (
          <p className="py-4 text-center text-muted-foreground text-sm">
            No templates yet. Create one from the sidebar's Templates section, or save a note as a
            template (⋯ → Templatize).
          </p>
        ) : (
          <div className="flex flex-col gap-2">
            <label htmlFor={searchId} className="sr-only">
              Search templates
            </label>
            <Input
              id={searchId}
              autoFocus
              role="combobox"
              aria-expanded
              aria-controls={listId}
              aria-autocomplete="list"
              aria-activedescendant={chosen ? optionId(chosen) : undefined}
              placeholder="Search templates…"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={onKeyDown}
              autoComplete="off"
              spellCheck={false}
            />
            <div
              ref={listRef}
              id={listId}
              role="listbox"
              aria-label="Templates"
              className="flex max-h-80 flex-col gap-0.5 overflow-y-auto"
            >
              {list.length === 0 && (
                <p className="py-4 text-center text-muted-foreground text-sm">
                  No template matches “{query.trim()}”.
                </p>
              )}
              {list.map((t) => (
                // Options are picked with the pointer or, through the search
                // box (aria-activedescendant), with the arrow keys and Enter.
                // biome-ignore lint/a11y/useKeyWithClickEvents: keyboard handled by the combobox input
                <div
                  key={t.id}
                  id={optionId(t)}
                  data-id={t.id}
                  role="option"
                  tabIndex={-1}
                  aria-selected={t.id === chosen?.id}
                  onClick={() => setPicked(t.id)}
                  onDoubleClick={() => start(t)}
                  className={cn(
                    "flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-accent/60",
                    t.id === chosen?.id && "bg-accent font-medium hover:bg-accent",
                  )}
                >
                  <DocTypeIcon type={t.type} className="text-muted-foreground" />
                  <span className="min-w-0 flex-1 truncate">{t.name}</span>
                  <span className="shrink-0 text-muted-foreground text-xs">
                    {t.project_id === null ? "Workspace" : t.project_name}
                  </span>
                </div>
              ))}
            </div>
          </div>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button disabled={!chosen} onClick={() => chosen && start(chosen)}>
            Create note
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
