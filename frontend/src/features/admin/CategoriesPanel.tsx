import { ArrowRightLeftIcon } from "lucide-react";
import { useId, useState } from "react";
import { toast } from "sonner";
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
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  useAdminCategories,
  useAdminRoles,
  useAdminUsers,
  useTransferCategory,
} from "@/lib/api/admin";
import { isApiError } from "@/lib/api/client";
import { apiErrorMessage } from "@/lib/api/errors";
import type { Category } from "@/lib/api/types";

/** Every category with its owner and the roles it is shared through. */
export function CategoriesPanel() {
  const categories = useAdminCategories();
  const roles = useAdminRoles();
  const [transfer, setTransfer] = useState<Category | null>(null);

  const sharedVia = new Map<number, string[]>();
  for (const r of roles.data ?? []) {
    for (const b of r.bindings) {
      const list = sharedVia.get(b.category_id) ?? [];
      list.push(b.can_write ? `${r.name} (write)` : b.can_read ? r.name : `${r.name} (view)`);
      sharedVia.set(b.category_id, list);
    }
  }
  const sorted = [...(categories.data ?? [])].sort((a, b) =>
    a.name.localeCompare(b.name, undefined, { sensitivity: "base" }),
  );

  return (
    <section className="flex flex-col gap-4">
      <div>
        <h2 className="font-semibold">Categories</h2>
        <p className="text-muted-foreground text-sm">
          Every category and its owner. Share one by binding a role to it (Roles tab).
        </p>
      </div>
      {categories.isPending ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-10" />
          <Skeleton className="h-10" />
        </div>
      ) : categories.isError ? (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(categories.error, "Could not load categories.")}
        </p>
      ) : sorted.length === 0 ? (
        <p className="py-6 text-center text-muted-foreground text-sm">No categories yet.</p>
      ) : (
        <div className="rounded-lg border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Category</TableHead>
                <TableHead>Owner</TableHead>
                <TableHead className="hidden md:table-cell">Shared via</TableHead>
                <TableHead className="hidden text-right sm:table-cell">Documents</TableHead>
                <TableHead className="w-10">
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {sorted.map((c) => (
                <TableRow key={c.id}>
                  <TableCell className="whitespace-normal">
                    <div className="flex flex-col">
                      <span className="break-words font-medium">{c.name}</span>
                      <span className="break-all text-muted-foreground text-xs">
                        notes/{c.slug}
                      </span>
                    </div>
                  </TableCell>
                  <TableCell>{c.owner_username || "—"}</TableCell>
                  <TableCell className="hidden md:table-cell">
                    <div className="flex flex-wrap gap-1">
                      {(sharedVia.get(c.id) ?? []).map((r) => (
                        <Badge key={r} variant="secondary">
                          {r}
                        </Badge>
                      ))}
                    </div>
                  </TableCell>
                  <TableCell className="hidden text-right tabular-nums sm:table-cell">
                    {c.document_count}
                  </TableCell>
                  <TableCell>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={`Transfer ownership of ${c.name}`}
                      title="Transfer ownership"
                      onClick={() => setTransfer(c)}
                    >
                      <ArrowRightLeftIcon />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
      <Dialog open={transfer !== null} onOpenChange={(o) => !o && setTransfer(null)}>
        <DialogContent className="sm:max-w-sm">
          {transfer && <TransferForm category={transfer} onDone={() => setTransfer(null)} />}
        </DialogContent>
      </Dialog>
    </section>
  );
}

function TransferForm({ category, onDone }: { category: Category; onDone: () => void }) {
  const id = useId();
  const users = useAdminUsers();
  const transfer = useTransferCategory();
  const [ownerId, setOwnerId] = useState("");
  const candidates = (users.data ?? []).filter((u) => u.id !== category.owner_id);

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        const owner = Number(ownerId);
        if (!owner) return;
        transfer.mutate(
          { id: category.id, ownerId: owner },
          {
            onSuccess: (c) => {
              toast.success(`${c.name} now belongs to ${c.owner_username}`);
              onDone();
            },
          },
        );
      }}
    >
      <DialogHeader>
        <DialogTitle>Transfer “{category.name}”</DialogTitle>
        <DialogDescription>
          The new owner gets full access; {category.owner_username || "the current owner"} keeps
          access only through roles.
        </DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-2">
        <Label htmlFor={id}>New owner</Label>
        <Select value={ownerId} onValueChange={setOwnerId}>
          <SelectTrigger id={id} className="w-full">
            <SelectValue placeholder={users.isPending ? "Loading…" : "Choose a user"} />
          </SelectTrigger>
          <SelectContent>
            {candidates.map((u) => (
              <SelectItem key={u.id} value={String(u.id)}>
                {u.username}
                {u.disabled && <span className="text-muted-foreground text-xs">(disabled)</span>}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {transfer.isError && (
        <p className="text-destructive text-sm" role="alert">
          {/* The generic category_name_taken text speaks to the owner; here the server's is clearer. */}
          {isApiError(transfer.error) && transfer.error.code === "category_name_taken"
            ? transfer.error.message
            : apiErrorMessage(transfer.error, "Could not transfer the category.")}
        </p>
      )}
      <DialogFooter>
        <Button type="submit" disabled={!ownerId || transfer.isPending}>
          {transfer.isPending ? "Transferring…" : "Transfer"}
        </Button>
      </DialogFooter>
    </form>
  );
}
