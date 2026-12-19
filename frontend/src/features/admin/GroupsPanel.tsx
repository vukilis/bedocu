// Admin → Groups (v5.1.0): a group is only a set of users. Projects and
// collections give a group access in their side panel (Permissions); SSO
// providers may sync memberships by group name (source "sso:<id>").

import ChevronDownIcon from "lucide-react/icons/chevron-down";
import PencilIcon from "lucide-react/icons/pencil";
import PlusIcon from "lucide-react/icons/plus";
import Trash2Icon from "lucide-react/icons/trash-2";
import XIcon from "lucide-react/icons/x";
import { type FormEvent, useId, useState } from "react";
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
import { Card, CardAction, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { type DirectoryPick, DirectoryPicker } from "@/features/directory/DirectoryPicker";
import {
  useAddGroupMember,
  useAdminGroups,
  useCreateGroup,
  useDeleteGroup,
  useGroupMembers,
  useRemoveGroupMember,
  useRenameGroup,
} from "@/lib/api/admin";
import { apiErrorMessage } from "@/lib/api/errors";
import type { Group, GroupMember } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { memberSource } from "./projects-admin";

export function GroupsPanel() {
  const groups = useAdminGroups();
  const [editing, setEditing] = useState<Group | "new" | null>(null);
  const [deleting, setDeleting] = useState<Group | null>(null);

  return (
    <Card>
      <CardContent className="flex flex-col gap-4">
        <div className="flex items-center justify-between gap-2">
          <div>
            <h2 className="font-semibold">Groups</h2>
            <p className="text-muted-foreground text-sm">
              Sets of users. Give a group access to a project or collection in its Settings →
              Permissions.
            </p>
          </div>
          <Button onClick={() => setEditing("new")}>
            <PlusIcon /> New group
          </Button>
        </div>

        {groups.isPending ? (
          <div className="flex flex-col gap-3">
            <Skeleton className="h-16" />
            <Skeleton className="h-16" />
          </div>
        ) : groups.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(groups.error, "Could not load groups.")}
          </p>
        ) : groups.data.length === 0 ? (
          <p className="py-6 text-center text-muted-foreground text-sm">No groups yet.</p>
        ) : (
          groups.data.map((g) => (
            <GroupCard
              key={g.id}
              group={g}
              onEdit={() => setEditing(g)}
              onDelete={() => setDeleting(g)}
            />
          ))
        )}

        <Dialog open={editing !== null} onOpenChange={(o) => !o && setEditing(null)}>
          <DialogContent className="sm:max-w-sm">
            {editing !== null && (
              <GroupForm
                group={editing === "new" ? null : editing}
                onDone={() => setEditing(null)}
              />
            )}
          </DialogContent>
        </Dialog>
        <DeleteGroupDialog group={deleting} onClose={() => setDeleting(null)} />
      </CardContent>
    </Card>
  );
}

function GroupCard({
  group,
  onEdit,
  onDelete,
}: {
  group: Group;
  onEdit: () => void;
  onDelete: () => void;
}) {
  const [open, setOpen] = useState(false);
  const listId = useId();
  return (
    <Card className="gap-4 py-4 shadow-none">
      <CardHeader className="sm:px-4">
        <CardTitle className="flex items-center gap-2">
          <button
            type="button"
            aria-expanded={open}
            aria-controls={listId}
            onClick={() => setOpen((o) => !o)}
            className="flex min-w-0 items-center gap-2 rounded-sm text-left outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <ChevronDownIcon
              className={cn("size-4 shrink-0 transition-transform", !open && "-rotate-90")}
              aria-hidden="true"
            />
            <span className="truncate">{group.name}</span>
            <span className="font-normal text-muted-foreground text-xs">
              {group.member_count} {group.member_count === 1 ? "member" : "members"}
            </span>
          </button>
        </CardTitle>
        <CardAction className="flex gap-1">
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={`Rename ${group.name}`}
            onClick={onEdit}
          >
            <PencilIcon />
          </Button>
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={`Delete ${group.name}`}
            onClick={onDelete}
          >
            <Trash2Icon />
          </Button>
        </CardAction>
        <GroupProjects group={group} />
      </CardHeader>
      {open && (
        <CardContent id={listId} className="sm:px-4">
          <Members group={group} />
        </CardContent>
      )}
    </Card>
  );
}

/** The projects the group has an entry on, compact. */
function GroupProjects({ group }: { group: Group }) {
  if (group.projects.length === 0) {
    return <p className="text-muted-foreground text-xs">No project entries.</p>;
  }
  return (
    <div className="flex flex-wrap gap-1">
      {group.projects.map((p) => (
        <Badge
          key={p.project_id}
          variant="outline"
          className="font-normal"
          title={`${p.project_name}: ${p.access}`}
        >
          {p.project_name} · {p.access}
        </Badge>
      ))}
    </div>
  );
}

function MemberSourceBadge({ member }: { member: GroupMember }) {
  const { label, title } = memberSource(member);
  return (
    <Badge
      variant={member.source.startsWith("sso:") ? "secondary" : "outline"}
      className="font-normal"
      title={title}
    >
      {label}
    </Badge>
  );
}

function Members({ group }: { group: Group }) {
  const members = useGroupMembers(group.id);
  const add = useAddGroupMember();
  const remove = useRemoveGroupMember();
  const [picked, setPicked] = useState<DirectoryPick | null>(null);
  const busy = add.isPending || remove.isPending;
  const list = members.data ?? [];

  const onAdd = (e: FormEvent) => {
    e.preventDefault();
    if (!picked) return;
    add.mutate(
      { groupId: group.id, userId: picked.id },
      {
        onSuccess: () => {
          toast.success(`Added ${picked.name} to ${group.name}`);
          setPicked(null);
        },
        onError: (err) => toast.error(apiErrorMessage(err, "Could not add the member.")),
      },
    );
  };

  return (
    <div className="flex flex-col gap-3">
      {members.isPending ? (
        <Skeleton className="h-8" />
      ) : members.isError ? (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(members.error, "Could not load the members.")}
        </p>
      ) : list.length === 0 ? (
        <p className="text-muted-foreground text-sm">No members yet.</p>
      ) : (
        <ul className="divide-y rounded-md border">
          {list.map((m) => (
            <li key={m.user_id} className="flex items-center gap-2 px-3 py-1.5">
              <span className="flex min-w-0 flex-1 items-baseline gap-2">
                <span className="truncate text-sm">{m.display_name || m.username}</span>
                <span className="truncate text-muted-foreground text-xs">@{m.username}</span>
              </span>
              <MemberSourceBadge member={m} />
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={`Remove ${m.username} from ${group.name}`}
                disabled={busy}
                onClick={() =>
                  remove.mutate(
                    { groupId: group.id, userId: m.user_id },
                    {
                      onError: (err) =>
                        toast.error(apiErrorMessage(err, "Could not remove the member.")),
                    },
                  )
                }
              >
                <XIcon />
              </Button>
            </li>
          ))}
        </ul>
      )}
      <form className="flex items-center gap-2" onSubmit={onAdd}>
        <DirectoryPicker
          kind="user"
          value={picked}
          exclude={list.map((m) => ({ kind: "user", id: m.user_id }))}
          onChange={setPicked}
          className="sm:max-w-xs"
        />
        <Button type="submit" size="sm" variant="outline" disabled={!picked || busy}>
          <PlusIcon /> Add member
        </Button>
      </form>
    </div>
  );
}

function GroupForm({ group, onDone }: { group: Group | null; onDone: () => void }) {
  const id = useId();
  const [name, setName] = useState(group?.name ?? "");
  const create = useCreateGroup();
  const rename = useRenameGroup();
  const m = group ? rename : create;

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const n = name.trim();
    const opts = {
      onSuccess: () => {
        toast.success(group ? `Renamed to ${n}` : `Created group ${n}`);
        onDone();
      },
    };
    if (group) rename.mutate({ id: group.id, name: n }, opts);
    else create.mutate({ name: n }, opts);
  }

  return (
    <form className="flex flex-col gap-4" onSubmit={onSubmit}>
      <DialogHeader>
        <DialogTitle>{group ? `Rename ${group.name}` : "New group"}</DialogTitle>
        <DialogDescription>
          {group
            ? "Members and access stay as they are. SSO providers match groups by name."
            : "Add members here, then give the group access in a project's Settings → Permissions."}
        </DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-n`}>Name</Label>
        <Input
          id={`${id}-n`}
          value={name}
          maxLength={64}
          autoFocus
          onChange={(e) => setName(e.target.value)}
        />
      </div>
      {m.isError && (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(m.error, "Could not save the group.")}
        </p>
      )}
      <DialogFooter>
        <Button type="submit" disabled={!name.trim() || name.trim() === group?.name || m.isPending}>
          {m.isPending ? "Saving…" : group ? "Save" : "Create group"}
        </Button>
      </DialogFooter>
    </form>
  );
}

function DeleteGroupDialog({ group, onClose }: { group: Group | null; onClose: () => void }) {
  const del = useDeleteGroup();
  return (
    <AlertDialog open={group !== null} onOpenChange={(o) => !o && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete group {group?.name}?</AlertDialogTitle>
          <AlertDialogDescription>
            {group?.member_count ?? 0} {group?.member_count === 1 ? "member loses" : "members lose"}{" "}
            the access the group grants on projects and collections. Users, projects and documents
            are not deleted.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={del.isPending}
            onClick={(e) => {
              e.preventDefault();
              if (!group) return;
              del.mutate(group.id, {
                onSuccess: () => {
                  onClose();
                  toast.success(`Deleted group ${group.name}`);
                },
                onError: (err) => {
                  onClose();
                  toast.error(apiErrorMessage(err, "Could not delete the group."));
                },
              });
            }}
          >
            Delete group
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
