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
import { CreateCategoryDialog } from "@/features/categories/CreateCategoryDialog";
import { useCategories, writableCategories } from "@/lib/api/categories";
import { cn } from "@/lib/utils";

const NEW = "__new__";

/**
 * Category picker for a note: writable categories (owned + role can_write),
 * then "+ New category…" which creates one inline and selects it. `value`
 * may be a category the user can only read (shown, disabled).
 */
export function CategorySelect({
  id,
  value,
  onChange,
  disabled,
  className,
}: {
  id?: string;
  className?: string;
  value: number | null;
  onChange: (categoryId: number) => void;
  disabled?: boolean;
}) {
  const categories = useCategories();
  const [creating, setCreating] = useState(false);
  const options = writableCategories(categories.data);
  const current = categories.data?.find((c) => c.id === value);
  if (current && !current.can_write) options.unshift(current);

  return (
    <>
      <Select
        value={value === null ? "" : String(value)}
        onValueChange={(v) => (v === NEW ? setCreating(true) : onChange(Number(v)))}
        disabled={disabled || categories.isPending}
      >
        <SelectTrigger id={id} className={cn("w-48", className)} aria-label="Category">
          <SelectValue placeholder={categories.isPending ? "Loading…" : "Choose a category"} />
        </SelectTrigger>
        <SelectContent position="popper" align="start">
          {options.map((c) => (
            <SelectItem key={c.id} value={String(c.id)} disabled={!c.can_write}>
              {c.name}
              {c.shared && <UsersIcon aria-label="shared" className="text-muted-foreground" />}
            </SelectItem>
          ))}
          {options.length > 0 && <SelectSeparator />}
          <SelectItem value={NEW}>
            <PlusIcon /> New category…
          </SelectItem>
        </SelectContent>
      </Select>
      <CreateCategoryDialog
        open={creating}
        onOpenChange={setCreating}
        onCreated={(c) => onChange(c.id)}
      />
    </>
  );
}
