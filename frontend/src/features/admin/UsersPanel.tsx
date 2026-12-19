import {
  BadgeCheckIcon,
  BanIcon,
  CheckCircleIcon,
  InfoIcon,
  KeyRoundIcon,
  LogOutIcon,
  MailIcon,
  MonitorSmartphoneIcon,
  MoreHorizontalIcon,
  PlusIcon,
  SearchIcon,
  ShieldCheckIcon,
  ShieldIcon,
  ShieldOffIcon,
  Trash2Icon,
  UserPenIcon,
  XIcon,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";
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
import { Card, CardContent } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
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
  useDeleteUser,
  useResetUserTotp,
  useRevokeUserSessions,
  useSetUserDisabled,
} from "@/lib/api/admin";
import { useAdminDeletePreview, useAdminUserList, useInviteUser } from "@/lib/api/admin-users";
import { useMe } from "@/lib/api/auth";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import type { AdminUser } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";
import { SessionsDialog } from "./SessionsDialog";
import { UserBulkBar } from "./UserBulkBar";
import { UserDetailSheet } from "./UserDetailSheet";
import {
  CreateUserDialog,
  EditRolesDialog,
  EditUserDialog,
  ResetPasswordDialog,
} from "./UserDialogs";
import { UserFilterBar } from "./UserFilterBar";
import {
  EMPTY_FILTER,
  isFiltered,
  selectionState,
  toApiFilter,
  toggleAllVisible,
  visibleSelection,
} from "./user-filters";

type DialogKind =
  | "detail"
  | "edit"
  | "roles"
  | "password"
  | "sessions"
  | "signout"
  | "invite"
  | "totp"
  | "disable"
  | "delete";

/** Typing in the search field waits this long before it asks the server. */
const SEARCH_DELAY_MS = 250;

export function UsersPanel() {
  const me = useMe().data;
  const prefs = usePreferences().data;
  const [filter, setFilter] = useState(EMPTY_FILTER);
  const [q, setQ] = useState("");
  useEffect(() => {
    const t = setTimeout(() => setQ(filter.q), SEARCH_DELAY_MS);
    return () => clearTimeout(t);
  }, [filter.q]);
  const apiFilter = useMemo(() => toApiFilter({ ...filter, q }), [filter, q]);
  const list = useAdminUserList(apiFilter);
  const users = useMemo(() => list.data?.pages.flatMap((p) => p.items) ?? [], [list.data]);
  const inviteAvailable = list.data?.pages[0]?.invite_available ?? false;

  const [selected, setSelected] = useState<ReadonlySet<number>>(() => new Set());
  const visibleIds = useMemo(() => users.map((u) => u.id), [users]);
  const selectedIds = visibleSelection(selected, visibleIds);
  const headerState = selectionState(selected, visibleIds);

  const [creating, setCreating] = useState(false);
  const [dialog, setDialog] = useState<{ kind: DialogKind; user: AdminUser } | null>(null);
  const close = () => setDialog(null);
  // Keep the dialog's user in sync with refetched data (e.g. session count).
  const target = dialog && (users.find((u) => u.id === dialog.user.id) ?? dialog.user);
  const open = (kind: DialogKind, user: AdminUser) => setDialog({ kind, user });

  return (
    <Card>
      <CardContent className="flex flex-col gap-4">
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

        <UserFilterBar value={filter} onChange={setFilter} />

        {selectedIds.length > 0 && (
          <UserBulkBar ids={selectedIds} users={users} onClear={() => setSelected(new Set())} />
        )}

        {list.isPending ? (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-10" />
            <Skeleton className="h-10" />
            <Skeleton className="h-10" />
          </div>
        ) : list.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(list.error, "Could not load users.")}
          </p>
        ) : users.length === 0 ? (
          <div className="flex flex-col items-center gap-2 rounded-lg border py-10 text-center text-muted-foreground text-sm">
            <SearchIcon className="size-5" />
            {isFiltered(filter) ? "No user matches these filters." : "No users yet."}
            {isFiltered(filter) && (
              <Button variant="outline" size="sm" onClick={() => setFilter(EMPTY_FILTER)}>
                <XIcon /> Clear filters
              </Button>
            )}
          </div>
        ) : (
          <div className="rounded-lg border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="w-10">
                    <Checkbox
                      aria-label="Select all shown users"
                      checked={headerState}
                      onCheckedChange={() => setSelected(toggleAllVisible(selected, visibleIds))}
                    />
                  </TableHead>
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
                {users.map((u) => (
                  <TableRow
                    key={u.id}
                    data-state={selected.has(u.id) ? "selected" : undefined}
                    className="cursor-pointer"
                    onClick={() => open("detail", u)}
                  >
                    {/* Clicks on the checkbox and the menu don't open the sheet. */}
                    <TableCell onClick={(e) => e.stopPropagation()}>
                      <Checkbox
                        aria-label={`Select ${u.username}`}
                        checked={selected.has(u.id)}
                        onCheckedChange={(c) => {
                          const next = new Set(selected);
                          if (c === true) next.add(u.id);
                          else next.delete(u.id);
                          setSelected(next);
                        }}
                      />
                    </TableCell>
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
                          {u.must_change_password && (
                            <KeyRoundIcon
                              role="img"
                              aria-label="Must change password"
                              className="ml-1.5 inline size-3.5 align-[-2px] text-amber-600"
                            >
                              <title>Must change password</title>
                            </KeyRoundIcon>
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
                    <TableCell onClick={(e) => e.stopPropagation()}>
                      <UserActions
                        user={u}
                        isSelf={u.id === me?.id}
                        canInvite={inviteAvailable && u.email !== "" && !u.disabled}
                        onOpen={(kind) => open(kind, u)}
                      />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
        {list.hasNextPage && (
          <Button
            variant="outline"
            className="self-center"
            disabled={list.isFetchingNextPage}
            onClick={() => void list.fetchNextPage()}
          >
            {list.isFetchingNextPage ? "Loading…" : "Load more"}
          </Button>
        )}

        <CreateUserDialog open={creating} onOpenChange={setCreating} />
        {target && (
          <>
            <UserDetailSheet
              user={target}
              open={dialog.kind === "detail"}
              onOpenChange={(o) => !o && close()}
              onSignOutEverywhere={() => open("signout", target)}
            />
            <EditUserDialog
              user={target}
              open={dialog.kind === "edit"}
              onOpenChange={(o) => !o && close()}
              onResetTotp={() => open("totp", target)}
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
            <SignOutEverywhereDialog
              user={target}
              isSelf={target.id === me?.id}
              open={dialog.kind === "signout"}
              onOpenChange={(o) => !o && close()}
            />
            <InviteDialog
              user={target}
              open={dialog.kind === "invite"}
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
      </CardContent>
    </Card>
  );
}

function UserActions({
  user,
  isSelf,
  canInvite,
  onOpen,
}: {
  user: AdminUser;
  isSelf: boolean;
  /** Mail works, password sign-in is on and the user has an email. */
  canInvite: boolean;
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
      <DropdownMenuContent align="end" className="w-52">
        <DropdownMenuItem onSelect={() => onOpen("detail")}>
          <InfoIcon /> Details
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => onOpen("edit")}>
          <UserPenIcon /> Edit profile
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => onOpen("roles")}>
          <ShieldIcon /> Edit roles
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => onOpen("sessions")}>
          <MonitorSmartphoneIcon /> Sessions ({user.session_count})
        </DropdownMenuItem>
        <DropdownMenuItem disabled={user.session_count === 0} onSelect={() => onOpen("signout")}>
          <LogOutIcon /> Sign out everywhere
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={() => onOpen("password")}>
          <KeyRoundIcon /> Reset password
        </DropdownMenuItem>
        {canInvite && (
          <DropdownMenuItem onSelect={() => onOpen("invite")}>
            <MailIcon /> Send invite
          </DropdownMenuItem>
        )}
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

function SignOutEverywhereDialog({
  user,
  isSelf,
  open,
  onOpenChange,
}: UserDialogProps & { isSelf: boolean }) {
  const revokeAll = useRevokeUserSessions();
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Sign {user.username} out everywhere?</AlertDialogTitle>
          <AlertDialogDescription>
            {isSelf
              ? "Every other session of yours ends; this one stays."
              : "Every session ends on its next request. They can sign in again right away."}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={revokeAll.isPending}
            onClick={(e) => {
              e.preventDefault();
              revokeAll.mutate(user.id, {
                onSuccess: (r) => {
                  onOpenChange(false);
                  toast.success(
                    `Signed out ${r.revoked} session${r.revoked === 1 ? "" : "s"} of ${user.username}`,
                  );
                },
                onError: (err) => {
                  onOpenChange(false);
                  toast.error(apiErrorMessage(err, "Could not sign the user out."));
                },
              });
            }}
          >
            {revokeAll.isPending ? "Signing out…" : "Sign out everywhere"}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

function InviteDialog({ user, open, onOpenChange }: UserDialogProps) {
  const invite = useInviteUser();
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Send an invite to {user.username}?</AlertDialogTitle>
          <AlertDialogDescription>
            We email {user.email} a link to set a password. It works once and expires in 24 hours;
            an earlier invite stops working. Opening it also verifies the email address.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            disabled={invite.isPending}
            onClick={(e) => {
              e.preventDefault();
              invite.mutate(user.id, {
                onSuccess: () => {
                  onOpenChange(false);
                  toast.success(`Invite sent to ${user.email}`);
                },
                onError: (err) => {
                  onOpenChange(false);
                  toast.error(apiErrorMessage(err, "Could not send the invite."));
                },
              });
            }}
          >
            {invite.isPending ? "Sending…" : "Send invite"}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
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
  const preview = useAdminDeletePreview(user.id, { enabled: open && user.project_count > 0 });
  const moved = preview.data?.projects ?? [];
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete {user.username}?</AlertDialogTitle>
          <AlertDialogDescription>
            This can't be undone. Their documents stay and show “deleted user” as the author.
          </AlertDialogDescription>
        </AlertDialogHeader>
        {user.project_count > 0 &&
          (preview.isPending ? (
            <Skeleton className="h-16" />
          ) : preview.isError ? (
            <p className="text-destructive text-sm" role="alert">
              {apiErrorMessage(preview.error, "Could not load the projects that would move.")}
            </p>
          ) : moved.length > 0 && preview.data.new_owner ? (
            <div className="flex flex-col gap-2 text-sm">
              <p>
                {moved.length === 1 ? "This project moves" : `These ${moved.length} projects move`}{" "}
                to <span className="font-medium">{preview.data.new_owner.username}</span>:
              </p>
              <ul className="flex max-h-48 flex-col gap-1 overflow-y-auto rounded-md border px-3 py-2">
                {moved.map((p) => (
                  <li key={p.id} className="truncate">
                    {p.name}
                    {p.new_name !== p.name && (
                      <span className="text-muted-foreground"> → renamed “{p.new_name}”</span>
                    )}
                  </li>
                ))}
              </ul>
            </div>
          ) : null)}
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
