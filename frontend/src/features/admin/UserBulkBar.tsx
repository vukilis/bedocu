import {
  BanIcon,
  CheckCircleIcon,
  ChevronDownIcon,
  LogOutIcon,
  ShieldMinusIcon,
  ShieldPlusIcon,
  UsersIcon,
  XIcon,
} from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useAdminGroups, useAdminRoles } from "@/lib/api/admin";
import { useBulkUsers } from "@/lib/api/admin-users";
import { apiErrorMessage } from "@/lib/api/errors";
import type { AdminBulkRequest, AdminUser } from "@/lib/api/types";
import { type BulkSummary, bulkActionDone, summarizeBulk, usersCount } from "./user-filters";

type Confirm = Pick<AdminBulkRequest, "action"> & {
  title: string;
  description: string;
  label: string;
};

/**
 * The toolbar shown while users are selected in Admin → Users (v6.0.0):
 * one request per action, each user handled on its own; failures are
 * listed afterwards.
 */
export function UserBulkBar({
  ids,
  users,
  onClear,
}: {
  ids: number[];
  users: readonly AdminUser[];
  onClear: () => void;
}) {
  const roles = useAdminRoles().data ?? [];
  const groups = useAdminGroups().data ?? [];
  const bulk = useBulkUsers();
  const [confirm, setConfirm] = useState<Confirm | null>(null);
  const [result, setResult] = useState<(BulkSummary & { title: string }) | null>(null);
  const count = usersCount(ids.length);

  const run = (req: Omit<AdminBulkRequest, "ids">, what: string) => {
    bulk.mutate(
      { ...req, ids },
      {
        onSuccess: (items) => {
          setConfirm(null);
          const names = new Map(users.map((u) => [u.id, u.username]));
          const s = summarizeBulk(items, names);
          const title = `${bulkActionDone(req.action)} ${what}${usersCount(s.done)}`;
          if (s.failed.length === 0) toast.success(title);
          else setResult({ ...s, title });
        },
        onError: (e) => {
          setConfirm(null);
          toast.error(apiErrorMessage(e, "The bulk action failed."));
        },
      },
    );
  };

  return (
    <div
      className="flex flex-wrap items-center gap-2 rounded-lg border bg-muted/40 px-3 py-2"
      role="toolbar"
      aria-label="Bulk actions"
    >
      <span className="font-medium text-sm">{count} selected</span>
      <Button
        variant="outline"
        size="sm"
        disabled={bulk.isPending}
        onClick={() =>
          setConfirm({
            action: "disable",
            title: `Disable ${count}?`,
            description:
              "They are signed out everywhere and can't sign in until enabled again. Your own account and the last admin are skipped.",
            label: "Disable",
          })
        }
      >
        <BanIcon /> Disable
      </Button>
      <Button
        variant="outline"
        size="sm"
        disabled={bulk.isPending}
        onClick={() => run({ action: "enable" }, "")}
      >
        <CheckCircleIcon /> Enable
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="sm" disabled={bulk.isPending}>
            Roles & groups <ChevronDownIcon />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-48">
          <DropdownMenuSub>
            <DropdownMenuSubTrigger>
              <ShieldPlusIcon /> Add role
            </DropdownMenuSubTrigger>
            <DropdownMenuSubContent>
              {roles.map((r) => (
                <DropdownMenuItem
                  key={r.id}
                  onSelect={() => run({ action: "add_role", role_id: r.id }, "")}
                >
                  {r.name}
                </DropdownMenuItem>
              ))}
            </DropdownMenuSubContent>
          </DropdownMenuSub>
          <DropdownMenuSub>
            <DropdownMenuSubTrigger>
              <ShieldMinusIcon /> Remove role
            </DropdownMenuSubTrigger>
            <DropdownMenuSubContent>
              {roles.map((r) => (
                <DropdownMenuItem
                  key={r.id}
                  onSelect={() => run({ action: "remove_role", role_id: r.id }, "")}
                >
                  {r.name}
                </DropdownMenuItem>
              ))}
            </DropdownMenuSubContent>
          </DropdownMenuSub>
          <DropdownMenuSub>
            <DropdownMenuSubTrigger disabled={groups.length === 0}>
              <UsersIcon /> Add to group
            </DropdownMenuSubTrigger>
            <DropdownMenuSubContent>
              {groups.map((g) => (
                <DropdownMenuItem
                  key={g.id}
                  onSelect={() => run({ action: "add_group", group_id: g.id }, `${g.name} · `)}
                >
                  {g.name}
                </DropdownMenuItem>
              ))}
            </DropdownMenuSubContent>
          </DropdownMenuSub>
        </DropdownMenuContent>
      </DropdownMenu>
      <Button
        variant="outline"
        size="sm"
        disabled={bulk.isPending}
        onClick={() =>
          setConfirm({
            action: "revoke_sessions",
            title: `Sign out ${count} everywhere?`,
            description:
              "Every session of theirs ends on its next request. Your own current session stays.",
            label: "Sign out",
          })
        }
      >
        <LogOutIcon /> Sign out
      </Button>
      <Button variant="ghost" size="sm" className="ml-auto" onClick={onClear}>
        <XIcon /> Clear selection
      </Button>

      <AlertDialog open={confirm !== null} onOpenChange={(o) => !o && setConfirm(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{confirm?.title}</AlertDialogTitle>
            <AlertDialogDescription>{confirm?.description}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={bulk.isPending}
              onClick={(e) => {
                e.preventDefault();
                if (confirm) run({ action: confirm.action }, "");
              }}
            >
              {bulk.isPending ? "Working…" : confirm?.label}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <Dialog open={result !== null} onOpenChange={(o) => !o && setResult(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{result?.title}</DialogTitle>
            <DialogDescription>
              {result && `${usersCount(result.failed.length)} could not be changed:`}
            </DialogDescription>
          </DialogHeader>
          <ul className="flex max-h-[50vh] flex-col divide-y overflow-y-auto rounded-md border text-sm">
            {result?.failed.map((f) => (
              <li key={f.id} className="flex flex-col px-3 py-2">
                <span className="font-medium">{f.name}</span>
                <span className="text-muted-foreground">{f.message}</span>
              </li>
            ))}
          </ul>
          <DialogFooter>
            <Button onClick={() => setResult(null)}>OK</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
