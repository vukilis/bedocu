// Shared pieces of the Settings managers (Projects, Collections, Templates).
import { MoreHorizontalIcon, PlusIcon, SearchIcon } from "lucide-react";
import { type FormEvent, type ReactNode, useId, useState } from "react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { apiErrorMessage } from "@/lib/api/errors";
import type { ProjectAccess } from "./managers";

/** Title, description, an optional extra control, the name filter and the primary button. */
export function ManagerHeader({
  title,
  description,
  filter,
  onFilterChange,
  filterLabel,
  newLabel,
  onNew,
  children,
}: {
  title: string;
  description: ReactNode;
  filter: string;
  onFilterChange: (v: string) => void;
  filterLabel: string;
  /** Omit to hide the button (the user can't create here). */
  newLabel?: string;
  onNew?: () => void;
  /** Extra controls before the filter (e.g. a project or scope select). */
  children?: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-3">
      <div>
        <h2 className="font-semibold">{title}</h2>
        <p className="text-muted-foreground text-sm">{description}</p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {children}
        <div className="relative min-w-40 flex-1">
          <SearchIcon
            className="-translate-y-1/2 pointer-events-none absolute top-1/2 left-2.5 size-4 text-muted-foreground"
            aria-hidden="true"
          />
          <Input
            type="search"
            value={filter}
            onChange={(e) => onFilterChange(e.target.value)}
            placeholder="Filter by name"
            aria-label={filterLabel}
            className="pl-8"
          />
        </div>
        {newLabel && onNew && (
          <Button onClick={onNew}>
            <PlusIcon /> {newLabel}
          </Button>
        )}
      </div>
    </div>
  );
}

/** Loading, error and empty states of a manager table; renders children otherwise. */
export function ManagerState({
  pending,
  error,
  errorText,
  empty,
  emptyText,
  children,
}: {
  pending: boolean;
  error: unknown;
  errorText: string;
  empty: boolean;
  emptyText: ReactNode;
  children: ReactNode;
}) {
  if (pending) {
    return (
      <div className="flex flex-col gap-2" role="status" aria-label="Loading">
        <Skeleton className="h-10" />
        <Skeleton className="h-10" />
      </div>
    );
  }
  if (error) {
    return (
      <p className="text-destructive text-sm" role="alert">
        {apiErrorMessage(error, errorText)}
      </p>
    );
  }
  if (empty) return <p className="py-6 text-center text-muted-foreground text-sm">{emptyText}</p>;
  return <div className="rounded-lg border">{children}</div>;
}

/** Access badge: stronger for full access. */
export function AccessBadge({ access, title }: { access: ProjectAccess; title?: string }) {
  return (
    <Badge
      variant={access === "Owner" || access === "Admin" ? "default" : "secondary"}
      title={title}
    >
      {access}
    </Badge>
  );
}

/** "⋯" trigger of a manager row. */
export function RowMenuTrigger({ label }: { label: string }) {
  return (
    <DropdownMenuTrigger asChild>
      <Button variant="ghost" size="icon-sm" aria-label={label}>
        <MoreHorizontalIcon />
      </Button>
    </DropdownMenuTrigger>
  );
}

/** A dialog with one name field (create or rename). Errors show inline. */
export function NameDialog({
  open,
  onOpenChange,
  ...form
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
} & NameFormProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-sm">
        {/* Remount on every open so the field and error start fresh. */}
        {open && <NameForm {...form} />}
      </DialogContent>
    </Dialog>
  );
}

interface NameFormProps {
  title: string;
  description?: string;
  initial?: string;
  submitText: string;
  pendingText: string;
  errorText: string;
  maxLength?: number;
  /** Saves the trimmed name; the caller closes the dialog on success. */
  onSubmit: (name: string) => Promise<unknown>;
}

function NameForm({
  title,
  description,
  initial = "",
  submitText,
  pendingText,
  errorText,
  maxLength = 100,
  onSubmit,
}: NameFormProps) {
  const id = useId();
  const [name, setName] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const trimmed = name.trim();
  const unchanged = !trimmed || trimmed === initial;

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (unchanged || busy) return;
    setBusy(true);
    setError(null);
    try {
      await onSubmit(trimmed);
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  }

  return (
    <form className="flex flex-col gap-4" onSubmit={submit}>
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        {description && <DialogDescription>{description}</DialogDescription>}
      </DialogHeader>
      <div className="flex flex-col gap-2">
        <Label htmlFor={id}>Name</Label>
        <Input
          id={id}
          value={name}
          maxLength={maxLength}
          autoFocus
          onFocus={(e) => e.currentTarget.select()}
          aria-invalid={error ? true : undefined}
          onChange={(e) => {
            setName(e.target.value);
            setError(null);
          }}
        />
        {error ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(error, errorText)}
          </p>
        ) : null}
      </div>
      <DialogFooter>
        <Button type="submit" disabled={unchanged || busy}>
          {busy ? pendingText : submitText}
        </Button>
      </DialogFooter>
    </form>
  );
}
