import {
  BadgeCheckIcon,
  BanIcon,
  CheckCircleIcon,
  KeyRoundIcon,
  MonitorSmartphoneIcon,
  MoreHorizontalIcon,
  PlusIcon,
  ShieldCheckIcon,
  ShieldIcon,
  ShieldOffIcon,
  Trash2Icon,
  UserPenIcon,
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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { formatBytes } from "@/features/settings/log-labels";
import {
  useAdminUsers,
  useDeleteUser,
  useResetUserTotp,
  useSetUserDisabled,
} from "@/lib/api/admin";
import { useMe } from "@/lib/api/auth";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import type { AdminUser } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";
import { SessionsDialog } from "./SessionsDialog";
import {
  CreateUserDialog,
  EditRolesDialog,
  EditUserDialog,
  ResetPasswordDialog,
} from "./UserDialogs";

type DialogKind = "edit" | "roles" | "password" | "sessions" | "totp" | "disable" | "delete";

export function UsersPanel() {
  const users = useAdminUsers();
  const me = useMe().data;
  const prefs = usePreferences().data;
  const [creating, setCreating] = useState(false);
  const [dialog, setDialog] = useState<{ kind: DialogKind; user: AdminUser } | null>(null);
  const close = () => setDialog(null);
  // Keep the dialog's user in sync with refetched data (e.g. session count).
  const target = dialog && (users.data?.find((u) => u.id === dialog.user.id) ?? dialog.user);

  return (
    <section className="flex flex-col gap-4">
      <div className="flex items-center justify-between gap-2">
        <div>
          <h2 className="font-semibold">Users</h2>
          <p className="text-muted-foreground text-sm">
            Create accounts, assign roles, and manage access.
          </p>
        </div>
        <Button onClick={() => setCreating(true)}>
          <PlusIcon /> New user
        </Button>
      </div>

      {users.isPending ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-10" />
          <Skeleton className="h-10" />
          <Skeleton className="h-10" />
        </div>
      ) : users.isError ? (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(users.error, "Could not load users.")}
        </p>
      ) : (
        <div className="rounded-lg border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>User</TableHead>
                <TableHead>Roles</TableHead>
                <TableHead className="hidden sm:table-cell">Status</TableHead>
                <TableHead className="hidden md:table-cell">Last login</TableHead>
                <TableHead className="hidden text-right md:table-cell">Attachments</TableHead>
                <TableHead className="hidden text-right sm:table-cell">Projects</TableHead>
                <TableHead className="w-10">
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {users.data.map((u) => (
                <TableRow key={u.id}>
                  <TableCell>
                    <div className="flex flex-col">
                      <span className="font-medium">
                        {u.username}
                        {u.id === me?.id && (
                          <span className="ml-1.5 font-normal text-muted-foreground text-xs">
                            (you)
                          </span>
                        )}
                        {u.totp_enabled && (
                          <ShieldCheckIcon
                            role="img"
                            aria-label="Two-factor on"
                            className="ml-1.5 inline size-3.5 align-[-2px] text-emerald-600 dark:text-emerald-500"
                          >
                            <title>Two-factor on</title>
                          </ShieldCheckIcon>
                        )}
                        {u.disabled && (
                          <Badge variant="destructive" className="ml-1.5 sm:hidden">
                            Disabled
                          </Badge>
                        )}
                      </span>
                      <span className="flex max-w-40 items-center gap-1 text-muted-foreground text-xs sm:max-w-56">
                        <span className="truncate">
                          {[u.display_name !== u.username && u.display_name, u.email]
                            .filter(Boolean)
                            .join(" · ")}
                        </span>
                        {u.email && u.email_verified && (
                          <BadgeCheckIcon
                            role="img"
                            aria-label="Verified email"
                            className="size-3.5 shrink-0 text-emerald-600 dark:text-emerald-500"
                          >
                            <title>Verified email</title>
                          </BadgeCheckIcon>
                        )}
                      </span>
                    </div>
                  </TableCell>
                  <TableCell>
                    <div className="flex flex-wrap gap-1">
                      {u.roles.map((r) => (
                        <Badge key={r.id} variant={r.name === "admin" ? "default" : "secondary"}>
                          {r.name}
                        </Badge>
                      ))}
                    </div>
                  </TableCell>
                  <TableCell className="hidden sm:table-cell">
                    {u.disabled ? (
                      <Badge variant="destructive">Disabled</Badge>
                    ) : (
                      <Badge variant="outline">Active</Badge>
                    )}
                  </TableCell>
                  <TableCell className="hidden text-muted-foreground md:table-cell">
                    {u.last_login_at ? formatDateTime(u.last_login_at, prefs) : "Never"}
                  </TableCell>
                  <TableCell
                    className="hidden text-right text-muted-foreground tabular-nums md:table-cell"
                    title={`${u.attachments_count} uploaded, ${u.attachments_bytes} bytes`}
                  >
                    {u.attachments_count > 0
                      ? `${u.attachments_count} · ${formatBytes(u.attachments_bytes)}`
                      : "0"}
                  </TableCell>
                  <TableCell className="hidden text-right tabular-nums sm:table-cell">
                    {u.project_count}
                  </TableCell>
                  <TableCell>
                    <UserActions
                      user={u}
                      isSelf={u.id === me?.id}
                      onOpen={(kind) => setDialog({ kind, user: u })}
                    />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      <CreateUserDialog open={creating} onOpenChange={setCreating} />
      {target && (
        <>
          <EditUserDialog
            user={target}
            open={dialog.kind === "edit"}
            onOpenChange={(o) => !o && close()}
            onResetTotp={() => setDialog({ kind: "totp", user: target })}
          />
          <ResetTotpDialog
            user={target}
            open={dialog.kind === "totp"}
            onOpenChange={(o) => !o && close()}
          />
          <EditRolesDialog
            user={target}
            open={dialog.kind === "roles"}
            onOpenChange={(o) => !o && close()}
          />
          <ResetPasswordDialog
            user={target}
            isSelf={target.id === me?.id}
            open={dialog.kind === "password"}
            onOpenChange={(o) => !o && close()}
          />
          <SessionsDialog
            user={target}
            open={dialog.kind === "sessions"}
            onOpenChange={(o) => !o && close()}
          />
          <DisableDialog
            user={target}
            open={dialog.kind === "disable"}
            onOpenChange={(o) => !o && close()}
          />
          <DeleteUserDialog
            user={target}
            open={dialog.kind === "delete"}
            onOpenChange={(o) => !o && close()}
          />
        </>
      )}
    </section>
  );
}

function UserActions({
  user,
  isSelf,
  onOpen,
}: {
  user: AdminUser;
  isSelf: boolean;
  onOpen: (k: DialogKind) => void;
}) {
  const setDisabled = useSetUserDisabled();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon-sm" aria-label={`Actions for ${user.username}`}>
          <MoreHorizontalIcon />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-48">
        <DropdownMenuItem onSelect={() => onOpen("edit")}>
          <UserPenIcon /> Edit profile
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => onOpen("roles")}>
          <ShieldIcon /> Edit roles
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => onOpen("sessions")}>
          <MonitorSmartphoneIcon /> Sessions ({user.session_count})
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => onOpen("password")}>
          <KeyRoundIcon /> Reset password
        </DropdownMenuItem>
        {user.totp_enabled && (
          <DropdownMenuItem onSelect={() => onOpen("totp")}>
            <ShieldOffIcon /> Reset two-factor
          </DropdownMenuItem>
        )}
        {!isSelf && (
          <>
            <DropdownMenuSeparator />
            {user.disabled ? (
              <DropdownMenuItem
                disabled={setDisabled.isPending}
                onSelect={() =>
                  setDisabled.mutate(
                    { id: user.id, disabled: false },
                    {
                      onSuccess: () => toast.success(`Enabled ${user.username}`),
                      onError: (e) => toast.error(apiErrorMessage(e, "Could not enable the user.")),
                    },
                  )
                }
              >
                <CheckCircleIcon /> Enable
              </DropdownMenuItem>
            ) : (
              <DropdownMenuItem onSelect={() => onOpen("disable")}>
                <BanIcon /> Disable
              </DropdownMenuItem>
            )}
            <DropdownMenuItem variant="destructive" onSelect={() => onOpen("delete")}>
              <Trash2Icon /> Delete
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

interface UserDialogProps {
  user: AdminUser;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

function DisableDialog({ user, open, onOpenChange }: UserDialogProps) {
  const setDisabled = useSetUserDisabled();
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Disable {user.username}?</AlertDialogTitle>
          <AlertDialogDescription>
            They are signed out everywhere right away and can't sign in until you enable the account
            again. Their projects and documents stay as they are.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={setDisabled.isPending}
            onClick={(e) => {
              e.preventDefault();
              setDisabled.mutate(
                { id: user.id, disabled: true },
                {
                  onSuccess: () => {
                    onOpenChange(false);
                    toast.success(`Disabled ${user.username}`);
                  },
                  onError: (err) => {
                    onOpenChange(false);
                    toast.error(apiErrorMessage(err, "Could not disable the user."));
                  },
                },
              );
            }}
          >
            Disable
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

function ResetTotpDialog({ user, open, onOpenChange }: UserDialogProps) {
  const reset = useResetUserTotp();
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Reset two-factor for {user.username}?</AlertDialogTitle>
          <AlertDialogDescription>
            Two-factor authentication is turned off and their recovery codes stop working. They sign
            in with their first factor alone until they set it up again. Only do this after you made
            sure the request really comes from them.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={reset.isPending}
            onClick={(e) => {
              e.preventDefault();
              reset.mutate(user.id, {
                onSuccess: () => {
                  onOpenChange(false);
                  toast.success(`Two-factor reset for ${user.username}`);
                },
                onError: (err) => {
                  onOpenChange(false);
                  toast.error(apiErrorMessage(err, "Could not reset two-factor."));
                },
              });
            }}
          >
            {reset.isPending ? "Resetting…" : "Reset two-factor"}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

function DeleteUserDialog({ user, open, onOpenChange }: UserDialogProps) {
  const del = useDeleteUser();
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete {user.username}?</AlertDialogTitle>
          <AlertDialogDescription>
            This can't be undone.{" "}
            {user.project_count > 0
              ? `Their ${user.project_count} ${user.project_count === 1 ? "project moves" : "projects move"} to the first admin (a name the admin already uses gets "(${user.username})" appended). `
              : ""}
            Their documents stay and show “deleted user” as the author.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={del.isPending}
            onClick={(e) => {
              e.preventDefault();
              del.mutate(user.id, {
                onSuccess: () => {
                  onOpenChange(false);
                  toast.success(`Deleted ${user.username}`);
                },
                onError: (err) => {
                  onOpenChange(false);
                  toast.error(apiErrorMessage(err, "Could not delete the user."));
                },
              });
            }}
          >
            {del.isPending ? "Deleting…" : "Delete user"}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
