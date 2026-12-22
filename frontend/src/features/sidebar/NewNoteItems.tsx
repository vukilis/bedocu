import { Link } from "@tanstack/react-router";
import { useId } from "react";
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
} from "@/components/ui/dropdown-menu";
import { DEFAULT_DOC_TYPE, DOC_TYPES } from "@/features/documents/doc-types";

/** Where a new note goes: /new's location search params. */
export interface NewNoteLocation {
  project: number;
  collection?: number;
  folder?: string;
}

/**
 * The "Note" group of a row's New submenu: one item per document type, each
 * a link to /new with the location and the type filled in (the default type
 * leaves ?type= out).
 */
export function NewNoteItems({ location }: { location: NewNoteLocation }) {
  const labelId = useId();
  return (
    <DropdownMenuGroup aria-labelledby={labelId}>
      <DropdownMenuLabel id={labelId} className="text-xs text-muted-foreground">
        Note
      </DropdownMenuLabel>
      {DOC_TYPES.map(({ type, label, Icon }) => (
        <DropdownMenuItem key={type} asChild>
          <Link to="/new" search={type === DEFAULT_DOC_TYPE ? location : { ...location, type }}>
            <Icon /> {label}
          </Link>
        </DropdownMenuItem>
      ))}
    </DropdownMenuGroup>
  );
}
