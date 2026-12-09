import { UsersIcon } from "lucide-react";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { readableCategories, useCategories } from "@/lib/api/categories";

const ALL = "0";

/**
 * "All categories" or one readable category (0 = all), for list filters.
 * View-only categories are left out: their archive and attachments are hidden.
 */
export function CategoryFilter({
  id,
  value,
  onChange,
}: {
  id?: string;
  value: number;
  onChange: (categoryId: number) => void;
}) {
  const categories = readableCategories(useCategories().data);
  return (
    <Select value={String(value)} onValueChange={(v) => onChange(Number(v))}>
      <SelectTrigger id={id} className="w-full sm:w-48" aria-label="Category">
        <SelectValue />
      </SelectTrigger>
      <SelectContent position="popper" align="start">
        <SelectItem value={ALL}>All categories</SelectItem>
        {categories.length > 0 && <SelectSeparator />}
        {categories.map((c) => (
          <SelectItem key={c.id} value={String(c.id)}>
            {c.name}
            {c.shared && <UsersIcon aria-label="shared" className="text-muted-foreground" />}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
