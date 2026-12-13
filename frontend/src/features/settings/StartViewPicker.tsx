import { useQuery } from "@tanstack/react-query";
import { useId, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { DocTypeIcon } from "@/features/documents/DocTypeBadge";
import {
  formatStartView,
  parseStartView,
  type StartKind,
  type StartTarget,
} from "@/features/start-view/start-view";
import { documentQueryOptions, viewOnlyDocument } from "@/lib/api/documents";
import { useProjects } from "@/lib/api/projects";
import { useSearch } from "@/lib/api/search";
import type { StartView } from "@/lib/api/types";
import { locationLabel } from "@/lib/location-label";

const KINDS: { value: StartKind; label: string }[] = [
  { value: "home", label: "Home" },
  { value: "last", label: "Last opened note" },
  { value: "search", label: "Search" },
  { value: "recent", label: "Recent changes" },
  { value: "project", label: "A project…" },
  { value: "document", label: "A note…" },
];

function isKind(v: string): v is StartKind {
  return KINDS.some((k) => k.value === v);
}

/**
 * The start view: a kind, plus a project or a note for `project:<id>` /
 * `document:<id>` (saved once one is picked).
 */
export function StartViewPicker({
  id,
  value,
  onChange,
}: {
  id: string;
  value: StartView;
  onChange: (v: StartView) => void;
}) {
  const saved = parseStartView(value);
  // Picking "A project…" / "A note…" waits for the target before saving.
  const [kind, setKind] = useState<StartKind>(saved.kind);
  const [lastValue, setLastValue] = useState(value);
  if (lastValue !== value) {
    setLastValue(value);
    setKind(saved.kind);
  }
  const save = (t: StartTarget) => onChange(formatStartView(t));

  return (
    <div className="flex flex-col items-stretch gap-2 sm:items-end">
      <Select
        value={kind}
        onValueChange={(v) => {
          if (!isKind(v)) return;
          setKind(v);
          if (v !== "project" && v !== "document") save({ kind: v });
        }}
      >
        <SelectTrigger id={id} className="w-56">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {KINDS.map((k) => (
            <SelectItem key={k.value} value={k.value}>
              {k.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {kind === "project" && (
        <ProjectSelect
          value={saved.kind === "project" ? saved.id : undefined}
          onChange={(pid) => save({ kind: "project", id: pid })}
        />
      )}
      {kind === "document" && (
        <DocumentPicker
          value={saved.kind === "document" ? saved.id : undefined}
          onChange={(did) => save({ kind: "document", id: did })}
        />
      )}
    </div>
  );
}

function ProjectSelect({
  value,
  onChange,
}: {
  value: number | undefined;
  onChange: (id: number) => void;
}) {
  const projects = useProjects().data ?? [];
  const known = value !== undefined && projects.some((p) => p.id === value);
  return (
    <Select
      value={known ? String(value) : ""}
      onValueChange={(v) => {
        const n = Number(v);
        if (n > 0) onChange(n);
      }}
    >
      <SelectTrigger className="w-56" aria-label="Start project">
        <SelectValue
          placeholder={value !== undefined ? "Project not available" : "Pick a project"}
        />
      </SelectTrigger>
      <SelectContent>
        {projects.map((p) => (
          <SelectItem key={p.id} value={String(p.id)}>
            {p.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/** A button with the chosen note's title that opens a small search to pick another. */
function DocumentPicker({
  value,
  onChange,
}: {
  value: number | undefined;
  onChange: (id: number) => void;
}) {
  const listId = useId();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const doc = useQuery({ ...documentQueryOptions(value ?? 0), enabled: value !== undefined });
  const summary = doc.data ?? viewOnlyDocument(doc.error);
  const search = useSearch(open ? query : "");
  const hits = search.data?.items ?? [];

  const label =
    value === undefined
      ? "Pick a note"
      : summary
        ? summary.title || "Untitled"
        : doc.isPending
          ? "Loading…"
          : "Note not available";

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="outline" className="w-56 justify-start truncate font-normal">
          {label}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-80 p-2">
        <Input
          autoFocus
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Search notes…"
          aria-label="Search notes"
          aria-controls={listId}
        />
        <ul id={listId} className="mt-2 flex max-h-64 flex-col overflow-y-auto">
          {query.trim() === "" ? (
            <li className="px-2 py-3 text-center text-muted-foreground text-xs">
              Type to find a note
            </li>
          ) : hits.length === 0 ? (
            <li className="px-2 py-3 text-center text-muted-foreground text-xs">
              {search.isFetching ? "Searching…" : "No notes found."}
            </li>
          ) : (
            hits.map((h) => (
              <li key={h.id}>
                <button
                  type="button"
                  onClick={() => {
                    onChange(h.id);
                    setOpen(false);
                    setQuery("");
                  }}
                  className="flex w-full gap-2 rounded-md px-2 py-1.5 text-left outline-none hover:bg-accent focus-visible:bg-accent"
                >
                  <DocTypeIcon type={h.type} className="mt-0.5 size-4 text-muted-foreground" />
                  <span className="flex min-w-0 flex-col">
                    <span className="truncate text-sm">{h.title || "Untitled"}</span>
                    <span className="truncate text-muted-foreground text-xs">
                      {locationLabel({
                        projectName: h.project_name,
                        collectionName: h.collection_name,
                        folder: h.folder,
                      })}
                    </span>
                  </span>
                </button>
              </li>
            ))
          )}
        </ul>
      </PopoverContent>
    </Popover>
  );
}
