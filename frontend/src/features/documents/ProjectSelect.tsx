import { PlusIcon, UsersIcon } from "lucide-react";
import { useState } from "react";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { CreateProjectDialog } from "@/features/projects/CreateProjectDialog";
import { useProjects, writableProjects } from "@/lib/api/projects";
import { cn } from "@/lib/utils";

const NEW = "__new__";

/**
 * Project picker for a note: writable projects (owned + role can_write),
 * then "+ New project…" which creates one inline and selects it. `value`
 * may be a project the user can only read (shown, disabled).
 */
export function ProjectSelect({
  id,
  value,
  onChange,
  disabled,
  className,
}: {
  id?: string;
  className?: string;
  value: number | null;
  onChange: (projectId: number) => void;
  disabled?: boolean;
}) {
  const projects = useProjects();
  const [creating, setCreating] = useState(false);
  const options = writableProjects(projects.data);
  const current = projects.data?.find((c) => c.id === value);
  if (current && !current.can_write_any) options.unshift(current);

  return (
    <>
      <Select
        value={value === null ? "" : String(value)}
        onValueChange={(v) => (v === NEW ? setCreating(true) : onChange(Number(v)))}
        disabled={disabled || projects.isPending}
      >
        <SelectTrigger id={id} className={cn("w-48", className)} aria-label="Project">
          <SelectValue placeholder={projects.isPending ? "Loading…" : "Choose a project"} />
        </SelectTrigger>
        <SelectContent position="popper" align="start">
          {options.map((c) => (
            <SelectItem key={c.id} value={String(c.id)} disabled={!c.can_write_any}>
              {c.name}
              {c.shared && <UsersIcon aria-label="shared" className="text-muted-foreground" />}
            </SelectItem>
          ))}
          {options.length > 0 && <SelectSeparator />}
          <SelectItem value={NEW}>
            <PlusIcon /> New project…
          </SelectItem>
        </SelectContent>
      </Select>
      <CreateProjectDialog
        open={creating}
        onOpenChange={setCreating}
        onCreated={(c) => onChange(c.id)}
      />
    </>
  );
}
