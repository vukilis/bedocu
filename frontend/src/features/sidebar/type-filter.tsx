import ListFilterIcon from "lucide-react/icons/list-filter";
import { createContext, useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { DOC_TYPES, docTypeInfo, isDocType } from "@/features/documents/doc-types";
import type { DocType } from "@/lib/api/types";
import { loadJSON, saveJSON } from "@/lib/storage";
import { cn } from "@/lib/utils";

const TYPE_FILTER_KEY = "sidebar-type-filter";
const ALL = "all";

/** The stored sidebar type filter; anything unknown means no filter. */
export function parseTypeFilter(v: unknown): DocType | null {
  return isDocType(v) ? v : null;
}

/** The sidebar's note type filter (null = all types), persisted in localStorage. */
export function useTypeFilter() {
  const [type, setType] = useState<DocType | null>(() =>
    parseTypeFilter(loadJSON(TYPE_FILTER_KEY)),
  );
  useEffect(() => saveJSON(TYPE_FILTER_KEY, type), [type]);
  return [type, setType] as const;
}

/** The active type filter, for the project trees' note lists. */
export const TypeFilterContext = createContext<DocType | null>(null);

/** Header button of the sidebar: show all notes or only one type. */
export function TypeFilterMenu({
  value,
  onChange,
}: {
  value: DocType | null;
  onChange: (type: DocType | null) => void;
}) {
  const label = value ? `Showing ${docTypeInfo(value).label} notes` : "Filter notes by type";
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={label}
          title={label}
          className={cn(value && "bg-sidebar-accent text-sidebar-accent-foreground")}
        >
          <ListFilterIcon />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuLabel>Show notes</DropdownMenuLabel>
        <DropdownMenuSeparator />
        <DropdownMenuRadioGroup
          value={value ?? ALL}
          onValueChange={(v) => onChange(parseTypeFilter(v))}
        >
          <DropdownMenuRadioItem value={ALL}>All types</DropdownMenuRadioItem>
          {DOC_TYPES.map(({ type, label, Icon }) => (
            <DropdownMenuRadioItem key={type} value={type}>
              <Icon aria-hidden="true" />
              {label}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
