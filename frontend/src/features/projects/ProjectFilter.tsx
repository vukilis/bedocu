import { UsersIcon } from "lucide-react";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { readableProjects, useProjects } from "@/lib/api/projects";

const ALL = "0";

/**
 * "All projects" or one readable project (0 = all), for list filters.
 * View-only projects are left out: their archive and attachments are hidden.
 */
export function ProjectFilter({
  id,
  value,
  onChange,
}: {
  id?: string;
  value: number;
  onChange: (projectId: number) => void;
}) {
  const projects = readableProjects(useProjects().data);
  return (
    <Select value={String(value)} onValueChange={(v) => onChange(Number(v))}>
      <SelectTrigger id={id} className="w-full sm:w-48" aria-label="Project">
        <SelectValue />
      </SelectTrigger>
      <SelectContent position="popper" align="start">
        <SelectItem value={ALL}>All projects</SelectItem>
        {projects.length > 0 && <SelectSeparator />}
        {projects.map((c) => (
          <SelectItem key={c.id} value={String(c.id)}>
            {c.name}
            {c.shared && <UsersIcon aria-label="shared" className="text-muted-foreground" />}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
