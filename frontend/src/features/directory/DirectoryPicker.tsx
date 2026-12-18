// A button that opens a search over the user/group directory
// (GET /api/v1/directory, v5.1.0): the side panel's Permissions tab and
// Admin → Groups pick users and groups with it.

import ChevronsUpDownIcon from "lucide-react/icons/chevrons-up-down";
import UserIcon from "lucide-react/icons/user";
import UsersIcon from "lucide-react/icons/users";
import { useId, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useDirectory } from "@/lib/api/directory";
import { cn } from "@/lib/utils";

export interface DirectoryPick {
  kind: "user" | "group";
  id: number;
  /** A user's display name (else username), or the group's name. */
  name: string;
  /** "@username" for users. */
  detail?: string;
}

/** Picks a user or a group; subjects listed in `exclude` (same kind and id) are hidden. */
export function DirectoryPicker({
  kind,
  value,
  exclude,
  onChange,
  className,
}: {
  kind: "user" | "group";
  value: Pick<DirectoryPick, "name"> | null;
  exclude: readonly { kind: string; id: number }[];
  onChange: (p: DirectoryPick) => void;
  className?: string;
}) {
  const listId = useId();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const dir = useDirectory(query, { enabled: open });
  const options: DirectoryPick[] =
    kind === "user"
      ? (dir.data?.users ?? []).map((u) => ({
          kind: "user",
          id: u.id,
          name: u.display_name || u.username,
          detail: `@${u.username}`,
        }))
      : (dir.data?.groups ?? []).map((g) => ({ kind: "group", id: g.id, name: g.name }));
  const taken = new Set(exclude.filter((e) => e.kind === kind).map((e) => e.id));
  const free = options.filter((o) => !taken.has(o.id));
  const Icon = kind === "user" ? UserIcon : UsersIcon;

  return (
    <Popover
      open={open}
      onOpenChange={(o) => {
        setOpen(o);
        if (!o) setQuery("");
      }}
    >
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className={cn("min-w-0 flex-1 justify-between font-normal", className)}
          aria-label={`Pick a ${kind}`}
        >
          <span className={cn("truncate", !value && "text-muted-foreground")}>
            {value?.name ?? `Pick a ${kind}…`}
          </span>
          <ChevronsUpDownIcon className="text-muted-foreground" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 p-2">
        <Input
          autoFocus
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder={`Search ${kind}s…`}
          aria-label={`Search ${kind}s`}
          aria-controls={listId}
        />
        <ul id={listId} className="mt-2 flex max-h-64 flex-col overflow-y-auto">
          {free.length === 0 ? (
            <li className="px-2 py-3 text-center text-muted-foreground text-xs">
              {dir.isFetching
                ? "Searching…"
                : dir.isError
                  ? `Could not load ${kind}s.`
                  : `No ${kind}s found.`}
            </li>
          ) : (
            free.map((o) => (
              <li key={o.id}>
                <button
                  type="button"
                  onClick={() => {
                    onChange(o);
                    setOpen(false);
                    setQuery("");
                  }}
                  className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm outline-none hover:bg-accent focus-visible:bg-accent"
                >
                  <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                  <span className="truncate">{o.name}</span>
                  {o.detail && (
                    <span className="truncate text-muted-foreground text-xs">{o.detail}</span>
                  )}
                </button>
              </li>
            ))
          )}
        </ul>
      </PopoverContent>
    </Popover>
  );
}
