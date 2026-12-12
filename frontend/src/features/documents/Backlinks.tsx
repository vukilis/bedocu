import { Link } from "@tanstack/react-router";
import { Link2Icon } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useProjects } from "@/lib/api/projects";
import { useBacklinks } from "@/lib/api/refs";
import { locationLabel } from "@/lib/location-label";
import { DocTypeIcon } from "./DocTypeBadge";
import { documentLink } from "./links";

/**
 * "Linked from": the notes (in projects I can read) that link to this one.
 * Hidden while there are none.
 */
export function BacklinksButton({ docId }: { docId: number }) {
  const backlinks = useBacklinks(docId).data ?? [];
  const projects = useProjects().data;
  if (backlinks.length === 0) return null;
  const label = `Linked from ${backlinks.length} ${backlinks.length === 1 ? "note" : "notes"}`;

  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="sm" className="gap-1 px-2" aria-label={label} title={label}>
          <Link2Icon />
          <span className="text-xs tabular-nums">{backlinks.length}</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-72 p-1">
        <h2 className="px-2 pt-1 pb-2 font-semibold text-sm">Linked from</h2>
        <ul className="max-h-80 overflow-y-auto">
          {backlinks.map((b) => {
            const cat = projects?.find((c) => c.id === b.project_id);
            if (!cat) return null;
            return (
              <li key={b.id}>
                <Link
                  {...documentLink(b, cat.slug)}
                  className="block rounded-md px-2 py-1.5 text-sm outline-none hover:bg-accent focus-visible:bg-accent"
                >
                  <span className="flex items-center gap-1.5 font-medium">
                    <DocTypeIcon type={b.type} className="text-muted-foreground" />
                    <span className="truncate">{b.title || "Untitled"}</span>
                  </span>
                  <span className="block truncate text-muted-foreground text-xs">
                    {locationLabel({
                      projectName: cat.name,
                      collectionName: b.collection_name,
                      folder: b.folder,
                    })}
                  </span>
                </Link>
              </li>
            );
          })}
        </ul>
      </PopoverContent>
    </Popover>
  );
}
