import { PencilIcon, PlusIcon, Trash2Icon, TriangleAlertIcon, XIcon } from "lucide-react";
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
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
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
import { Textarea } from "@/components/ui/textarea";
import {
  type BindingAccess,
  useAdminProjects,
  useAdminRoles,
  useCreateRole,
  useDeleteBinding,
  useDeleteRole,
  useSetBinding,
  useUpdateRole,
} from "@/lib/api/admin";
import { apiErrorMessage } from "@/lib/api/errors";
import type { Role, RoleBinding } from "@/lib/api/types";

const ADMIN_ROLE_ID = 1;
// Every user has the built-in user role, so binding it shares a project with everyone.
const USER_ROLE_ID = 2;

export function RolesPanel() {
  const roles = useAdminRoles();
  const [editing, setEditing] = useState<Role | "new" | null>(null);
  const [deleting, setDeleting] = useState<Role | null>(null);

  return (
    <Card>
      <CardContent className="flex flex-col gap-4">
        <div className="flex items-center justify-between gap-2">
          <div>
            <h2 className="font-semibold">Roles</h2>
            <p className="text-muted-foreground text-sm">
              Bind a role to projects to share them with everyone who has the role.
            </p>
          </div>
          <Button onClick={() => setEditing("new")}>
            <PlusIcon /> New role
          </Button>
        </div>

        {roles.isPending ? (
          <div className="flex flex-col gap-3">
            <Skeleton className="h-32" />
            <Skeleton className="h-32" />
          </div>
        ) : roles.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(roles.error, "Could not load roles.")}
          </p>
        ) : (
          roles.data.map((r) => (
            <RoleCard
              key={r.id}
              role={r}
              onEdit={() => setEditing(r)}
              onDelete={() => setDeleting(r)}
            />
          ))
        )}

        <Dialog open={editing !== null} onOpenChange={(o) => !o && setEditing(null)}>
          <DialogContent className="sm:max-w-sm">
            {editing !== null && (
              <RoleForm role={editing === "new" ? null : editing} onDone={() => setEditing(null)} />
            )}
          </DialogContent>
        </Dialog>
        <DeleteRoleDialog role={deleting} onClose={() => setDeleting(null)} />
      </CardContent>
    </Card>
  );
}

function RoleCard({
  role,
  onEdit,
  onDelete,
}: {
  role: Role;
  onEdit: () => void;
  onDelete: () => void;
}) {
  return (
    <Card className="gap-4 py-4 shadow-none">
      <CardHeader className="sm:px-4">
        <CardTitle className="flex items-center gap-2">
          {role.name}
          {role.builtin && <Badge variant="secondary">built-in</Badge>}
          <span className="font-normal text-muted-foreground text-xs">
            {role.user_count} {role.user_count === 1 ? "user" : "users"}
          </span>
        </CardTitle>
        {role.description && <CardDescription>{role.description}</CardDescription>}
        {!role.builtin && (
          <CardAction className="flex gap-1">
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={`Edit ${role.name}`}
              onClick={onEdit}
            >
              <PencilIcon />
            </Button>
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={`Delete ${role.name}`}
              onClick={onDelete}
            >
              <Trash2Icon />
            </Button>
          </CardAction>
        )}
      </CardHeader>
      <CardContent className="sm:px-4">
        {role.id === ADMIN_ROLE_ID ? (
          <p className="text-muted-foreground text-sm">Full access to every project.</p>
        ) : (
          <Bindings role={role} />
        )}
      </CardContent>
    </Card>
  );
}

function Bindings({ role }: { role: Role }) {
  const setBinding = useSetBinding();
  const deleteBinding = useDeleteBinding();
  const onError = (e: unknown) => toast.error(apiErrorMessage(e, "Could not update the access."));
  const update = (b: RoleBinding, access: BindingAccess) =>
    setBinding.mutate({ roleId: role.id, projectId: b.project_id, access }, { onError });
  const remove = (b: RoleBinding) =>
    deleteBinding.mutate({ roleId: role.id, projectId: b.project_id }, { onError });

  return (
    <div className="flex flex-col gap-3">
      {role.bindings.length === 0 ? (
        <p className="text-muted-foreground text-sm">
          {role.id === USER_ROLE_ID
            ? "No projects. Binding the built-in user role shares a project with every user."
            : "No projects yet."}
        </p>
      ) : (
        <>
          {role.id === USER_ROLE_ID && <EveryoneWarning />}
          <div className="rounded-md border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Project</TableHead>
                  <TableHead
                    className="w-12 px-1 sm:w-16 sm:px-2 text-center"
                    title="Titles only, no content"
                  >
                    View
                  </TableHead>
                  <TableHead className="w-12 px-1 sm:w-16 sm:px-2 text-center">Read</TableHead>
                  <TableHead className="w-12 px-1 sm:w-16 sm:px-2 text-center">Write</TableHead>
                  <TableHead className="w-10">
                    <span className="sr-only">Remove</span>
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {role.bindings.map((b) => (
                  <TableRow key={b.project_id}>
                    <TableCell className="whitespace-normal">
                      <span className="break-words">{b.project_name}</span>
                      <span className="block text-muted-foreground text-xs sm:ml-1.5 sm:inline">
                        owner {b.owner_username || "—"}
                      </span>
                    </TableCell>
                    {/* Write → read → view: ticking a level ticks the ones before it,
                        unticking one unticks the ones after it; unticking view
                        removes the binding. */}
                    <TableCell className="px-1 text-center sm:px-2">
                      <Checkbox
                        aria-label={`View ${b.project_name}`}
                        checked={b.can_view}
                        onCheckedChange={(c) => (c === true ? update(b, "view") : remove(b))}
                      />
                    </TableCell>
                    <TableCell className="px-1 text-center sm:px-2">
                      <Checkbox
                        aria-label={`Read ${b.project_name}`}
                        checked={b.can_read}
                        onCheckedChange={(c) => update(b, c === true ? "read" : "view")}
                      />
                    </TableCell>
                    <TableCell className="px-1 text-center sm:px-2">
                      <Checkbox
                        aria-label={`Write ${b.project_name}`}
                        checked={b.can_write}
                        onCheckedChange={(c) => update(b, c === true ? "write" : "read")}
                      />
                    </TableCell>
                    <TableCell>
                      <Button
                        variant="ghost"
                        size="icon-xs"
                        aria-label={`Remove ${b.project_name}`}
                        onClick={() => remove(b)}
                      >
                        <XIcon />
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        </>
      )}
      <AddBinding role={role} />
    </div>
  );
}

function AddBinding({ role }: { role: Role }) {
  const projects = useAdminProjects();
  const setBinding = useSetBinding();
  const [projectId, setProjectId] = useState("");
  const [access, setAccess] = useState<BindingAccess>("read");
  const [confirming, setConfirming] = useState(false);
  const bound = new Set(role.bindings.map((b) => b.project_id));
  const available = (projects.data ?? []).filter((c) => !bound.has(c.id));
  if (projects.isSuccess && available.length === 0) return null;
  const selected = available.find((c) => String(c.id) === projectId);

  const add = () => {
    if (!selected) return;
    setBinding.mutate(
      { roleId: role.id, projectId: selected.id, access },
      {
        onSuccess: () => setProjectId(""),
        onError: (err) => toast.error(apiErrorMessage(err, "Could not add the project.")),
      },
    );
  };

  return (
    <form
      className="flex flex-wrap items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        if (role.id === USER_ROLE_ID) setConfirming(true);
        else add();
      }}
    >
      <Select value={projectId} onValueChange={setProjectId}>
        <SelectTrigger
          size="sm"
          className="w-full sm:w-56"
          aria-label={`Project to add to ${role.name}`}
        >
          <SelectValue placeholder="Add a project…" />
        </SelectTrigger>
        <SelectContent>
          {available.map((c) => (
            <SelectItem key={c.id} value={String(c.id)}>
              {c.name}
              <span className="text-muted-foreground text-xs">({c.owner_username})</span>
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Select
        value={access}
        onValueChange={(v) => setAccess(v === "write" || v === "view" ? v : "read")}
      >
        <SelectTrigger size="sm" className="flex-1 sm:w-36 sm:flex-none" aria-label="Access">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="view">View (titles only)</SelectItem>
          <SelectItem value="read">Read</SelectItem>
          <SelectItem value="write">Read &amp; write</SelectItem>
        </SelectContent>
      </Select>
      <Button
        type="submit"
        size="sm"
        variant="outline"
        disabled={!projectId || setBinding.isPending}
      >
        <PlusIcon /> Add
      </Button>
      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Share {selected?.name} with every user?</AlertDialogTitle>
            <AlertDialogDescription>
              Every user has the built-in user role, so all of them will be able to{" "}
              {access === "write"
                ? "read and edit this project and its documents"
                : access === "read"
                  ? "read this project and its documents"
                  : "see this project and its document titles (not their content)"}
              , including users created later.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction onClick={add}>Share with everyone</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </form>
  );
}

function EveryoneWarning() {
  return (
    <p className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-amber-900 text-sm dark:text-amber-200">
      <TriangleAlertIcon className="mt-0.5 size-4 shrink-0" aria-hidden />
      Every user can see the projects below: all users have the built-in user role.
    </p>
  );
}

function RoleForm({ role, onDone }: { role: Role | null; onDone: () => void }) {
  const id = useId();
  const [name, setName] = useState(role?.name ?? "");
  const [description, setDescription] = useState(role?.description ?? "");
  const create = useCreateRole();
  const update = useUpdateRole();
  const m = role ? update : create;

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const body = { name: name.trim(), description: description.trim() };
    const opts = {
      onSuccess: () => {
        toast.success(role ? `Saved ${body.name}` : `Created role ${body.name}`);
        onDone();
      },
    };
    if (role) update.mutate({ id: role.id, ...body }, opts);
    else create.mutate(body, opts);
  }

  return (
    <form className="flex flex-col gap-4" onSubmit={onSubmit}>
      <DialogHeader>
        <DialogTitle>{role ? `Edit ${role.name}` : "New role"}</DialogTitle>
        <DialogDescription>
          {role
            ? "Members and project bindings stay as they are."
            : "Assign it to users (Users tab) and bind it to projects here."}
        </DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-n`}>Name</Label>
        <Input
          id={`${id}-n`}
          value={name}
          maxLength={50}
          autoFocus
          onChange={(e) => setName(e.target.value)}
        />
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-d`}>Description (optional)</Label>
        <Textarea
          id={`${id}-d`}
          value={description}
          maxLength={200}
          rows={2}
          onChange={(e) => setDescription(e.target.value)}
        />
      </div>
      {m.isError && (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(m.error, "Could not save the role.")}
        </p>
      )}
      <DialogFooter>
        <Button type="submit" disabled={!name.trim() || m.isPending}>
          {m.isPending ? "Saving…" : role ? "Save" : "Create role"}
        </Button>
      </DialogFooter>
    </form>
  );
}

function DeleteRoleDialog({ role, onClose }: { role: Role | null; onClose: () => void }) {
  const del = useDeleteRole();
  return (
    <AlertDialog open={role !== null} onOpenChange={(o) => !o && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete role {role?.name}?</AlertDialogTitle>
          <AlertDialogDescription>
            {role?.user_count ?? 0} {role?.user_count === 1 ? "user loses" : "users lose"} the
            access it grants to {role?.bindings.length ?? 0}{" "}
            {role?.bindings.length === 1 ? "project" : "projects"}. Projects and documents are not
            deleted.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={del.isPending}
            onClick={(e) => {
              e.preventDefault();
              if (!role) return;
              del.mutate(role.id, {
                onSuccess: () => {
                  onClose();
                  toast.success(`Deleted role ${role.name}`);
                },
                onError: (err) => {
                  onClose();
                  toast.error(apiErrorMessage(err, "Could not delete the role."));
                },
              });
            }}
          >
            Delete role
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
