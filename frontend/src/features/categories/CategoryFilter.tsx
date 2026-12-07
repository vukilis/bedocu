import { UsersIcon } from "lucide-react";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useCategories } from "@/lib/api/categories";

const ALL = "0";

/** "All categories" or one readable category (0 = all), for list filters. */
export function CategoryFilter({
  id,
  value,
  onChange,
}: {
  id?: string;
  value: number;
  onChange: (categoryId: number) => void;
}) {
  const categories = useCategories();
  return (
    <Select value={String(value)} onValueChange={(v) => onChange(Number(v))}>
      <SelectTrigger id={id} className="w-48" aria-label="Category">
        <SelectValue />
      </SelectTrigger>
      <SelectContent position="popper" align="start">
        <SelectItem value={ALL}>All categories</SelectItem>
        {categories.data && categories.data.length > 0 && <SelectSeparator />}
        {categories.data?.map((c) => (
          <SelectItem key={c.id} value={String(c.id)}>
            {c.name}
            {c.shared && <UsersIcon aria-label="shared" className="text-muted-foreground" />}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
