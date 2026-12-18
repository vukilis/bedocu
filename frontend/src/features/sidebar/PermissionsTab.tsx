// Permissions tab of the project/collection side panel (v2.4.0, v5.1.0):
// role bindings, user entries and group entries in one list. Project
// managers add users and groups from the directory; a collection override
// can only target a subject that has a project entry.

import type { LucideIcon } from "lucide-react";
import PlusIcon from "lucide-react/icons/plus";
import ShieldIcon from "lucide-react/icons/shield";
import Trash2Icon from "lucide-react/icons/trash-2";
import UserIcon from "lucide-react/icons/user";
import UsersIcon from "lucide-react/icons/users";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { DirectoryPicker } from "@/features/directory/DirectoryPicker";
import { isApiError } from "@/lib/api/client";
import { apiErrorMessage } from "@/lib/api/errors";
import {
  useCollectionPermissions,
  useDeleteCollectionPermission,
  useDeleteProjectPermission,
  useDeleteSubjectPermission,
  useProjectPermissions,
  useSetCollectionPermission,
  useSetProjectPermission,
  useSetSubjectPermission,
} from "@/lib/api/permissions";
import type { AclAccess, PermissionRole, Project } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import {
  ACCESS_LEVELS,
  ACL_LEVELS,
  accessLabel,
  collectionAccessRows,
  collectionEntries,
  compareAccess,
  parseAccess,
  parseAclAccess,
  projectEntries,
  type SubjectEntry,
  type SubjectKind,
  subjectKey,
  unboundRoles,
  withoutEntries,
} from "./access";

const SUBJECT_ICONS: Record<SubjectKind, LucideIcon> = {
  role: ShieldIcon,
  user: UserIcon,
  group: UsersIcon,
};

const SUBJECT_LABELS: Record<SubjectKind, string> = { role: "Role", user: "User", group: "Group" };

function SubjectIcon({ kind }: { kind: SubjectKind }) {
  const Icon = SUBJECT_ICONS[kind];
  return (
    <span title={SUBJECT_LABELS[kind]} className="shrink-0 text-muted-foreground">
      <Icon className="size-4" aria-hidden="true" />
      <span className="sr-only">{SUBJECT_LABELS[kind]}</span>
    </span>
  );
}

/** View / Read / Write (/ Manage for users and groups) picker, each with what it allows. */
function AccessSelect({
  value,
  onChange,
  label,
  manage,
  disabled,
}: {
  value: AclAccess;
  onChange: (v: AclAccess) => void;
  label: string;
  /** Offer Manage (users and groups only). */
  manage: boolean;
  disabled?: boolean;
}) {
  const levels = manage ? ACL_LEVELS : ACCESS_LEVELS;
  return (
    <Select
      value={value}
      onValueChange={(v) => onChange(manage ? parseAclAccess(v) : parseAccess(v))}
      disabled={disabled}
    >
      <SelectTrigger size="sm" className="w-28 shrink-0" aria-label={label}>
        {/* Only the label in the trigger; the items also carry a description. */}
        <SelectValue>{accessLabel(value)}</SelectValue>
      </SelectTrigger>
      <SelectContent>
        {levels.map((a) => (
          <SelectItem key={a.level} value={a.level}>
            <span className="flex flex-col">
              <span>{a.label}</span>
              <span className="text-muted-foreground text-xs">{a.description}</span>
            </span>
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

function AccessLegend() {
  return (
    <ul className="flex flex-col gap-0.5 text-muted-foreground text-xs">
      {ACL_LEVELS.map((a) => (
        <li key={a.level}>
          <span className="font-medium text-foreground">{a.label}</span>: {a.description}
          {a.level === "manage" ? " (users and groups only)." : "."}
        </li>
      ))}
    </ul>
  );
}

/** Loading / error state of a permissions answer; null when the data is there. */
function PermissionsState({ query }: { query: { isPending: boolean; error: unknown } }) {
  if (query.isPending) {
    return (
      <div className="flex flex-col gap-2" role="status" aria-label="Loading permissions">
        <Skeleton className="h-8 w-full" />
        <Skeleton className="h-8 w-full" />
      </div>
    );
  }
  const err = query.error;
  return (
    <p className="text-muted-foreground text-sm" role="alert">
      {isApiError(err) && err.status === 403
        ? "You can't manage the permissions here."
        : apiErrorMessage(err, "Could not load the permissions.")}
    </p>
  );
}

function EntryName({ entry, hint }: { entry: SubjectEntry; hint?: string }) {
  return (
    <>
      <SubjectIcon kind={entry.kind} />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-sm">
          {entry.name}
          {entry.detail && (
            <span className="ml-1 text-muted-foreground text-xs">{entry.detail}</span>
          )}
        </span>
        {hint && <span className="text-muted-foreground text-xs">{hint}</span>}
      </span>
    </>
  );
}

/** A role, user or group row: icon, name, access select, remove. */
function EntryRow({
  entry,
  hint,
  busy,
  onAccess,
  onRemove,
}: {
  entry: SubjectEntry;
  hint?: string;
  busy: boolean;
  onAccess: (a: AclAccess) => void;
  onRemove: () => void;
}) {
  return (
    <li className="flex items-center gap-2 py-1.5">
      <EntryName entry={entry} hint={hint} />
      <AccessSelect
        value={entry.access}
        onChange={onAccess}
        label={`Access of ${entry.name}`}
        manage={entry.kind !== "role"}
        disabled={busy}
      />
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={`Remove ${entry.name}`}
        disabled={busy}
        onClick={onRemove}
      >
        <Trash2Icon />
      </Button>
    </li>
  );
}

type Picked = Pick<SubjectEntry, "kind" | "id" | "name">;

/** A Select over a fixed list of subjects (roles; a collection's project users and groups). */
function ListPicker({
  kind,
  options,
  value,
  onChange,
}: {
  kind: SubjectKind;
  options: readonly Picked[];
  value: Picked | null;
  onChange: (p: Picked) => void;
}) {
  const what = SUBJECT_LABELS[kind].toLowerCase();
  return (
    <Select
      value={value ? String(value.id) : ""}
      onValueChange={(v) => {
        const o = options.find((x) => String(x.id) === v);
        if (o) onChange(o);
      }}
    >
      <SelectTrigger size="sm" className="min-w-0 flex-1" aria-label={`Pick a ${what}`}>
        <SelectValue placeholder={`Pick a ${what}…`} />
      </SelectTrigger>
      <SelectContent>
        {options.map((o) => (
          <SelectItem key={o.id} value={String(o.id)}>
            {o.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/**
 * "Add" form: the subject kind, a subject and its access. Roles come from
 * `roles`; users and groups from `candidates` when given (collection
 * overrides), else from a directory search that skips `exclude`.
 */
function AddEntryForm({
  roles,
  candidates,
  exclude,
  busy,
  submitLabel,
  emptyText,
  onAdd,
}: {
  roles: readonly PermissionRole[];
  candidates?: readonly SubjectEntry[];
  exclude: readonly SubjectEntry[];
  busy: boolean;
  submitLabel: string;
  /** Shown when nothing at all can be added (candidates mode only). */
  emptyText: string;
  onAdd: (subject: Picked, access: AclAccess, done: () => void) => void;
}) {
  const [kind, setKind] = useState<SubjectKind>("role");
  const [picked, setPicked] = useState<Picked | null>(null);
  const [access, setAccess] = useState<AclAccess>("read");
  const roleOptions: Picked[] = roles.map((r) => ({ kind: "role", id: r.id, name: r.name }));
  if (candidates && roleOptions.length === 0 && candidates.length === 0) {
    return <p className="text-muted-foreground text-xs">{emptyText}</p>;
  }

  const switchKind = (k: SubjectKind) => {
    setKind(k);
    setPicked(null);
    if (k === "role" && access === "manage") setAccess("write");
  };

  return (
    <form
      className="flex flex-col gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        if (picked) onAdd(picked, access, () => setPicked(null));
      }}
    >
      <fieldset className="flex gap-1" aria-label="Kind">
        {(["role", "user", "group"] as const).map((k) => (
          <Button
            key={k}
            type="button"
            size="sm"
            variant={kind === k ? "secondary" : "ghost"}
            aria-pressed={kind === k}
            onClick={() => switchKind(k)}
          >
            <SubjectIcon kind={k} />
            {SUBJECT_LABELS[k]}
          </Button>
        ))}
      </fieldset>
      <div className="flex items-center gap-2">
        {kind === "role" ? (
          roleOptions.length === 0 ? (
            <p className="min-w-0 flex-1 text-muted-foreground text-xs">No role left to add.</p>
          ) : (
            <ListPicker kind="role" options={roleOptions} value={picked} onChange={setPicked} />
          )
        ) : candidates ? (
          (() => {
            const opts = candidates.filter((c) => c.kind === kind);
            return opts.length === 0 ? (
              <p className="min-w-0 flex-1 text-muted-foreground text-xs">
                No {kind} left: add one to the project first.
              </p>
            ) : (
              <ListPicker kind={kind} options={opts} value={picked} onChange={setPicked} />
            );
          })()
        ) : (
          <DirectoryPicker
            kind={kind}
            value={picked}
            exclude={exclude}
            onChange={(p) => setPicked({ kind: p.kind, id: p.id, name: p.name })}
          />
        )}
        <AccessSelect value={access} onChange={setAccess} label="Access" manage={kind !== "role"} />
        <Button type="submit" size="sm" variant="outline" disabled={!picked || busy}>
          <PlusIcon /> {submitLabel}
        </Button>
      </div>
    </form>
  );
}

const toastError = (fallback: string) => (err: unknown) =>
  toast.error(apiErrorMessage(err, fallback));

/** Sets or removes an entry of any kind on a project or collection. */
function useEntryMutations(scope: "projects" | "collections", id: number, projectId: number) {
  const setProject = useSetProjectPermission();
  const delProject = useDeleteProjectPermission();
  const setCollection = useSetCollectionPermission();
  const delCollection = useDeleteCollectionPermission();
  const setSubject = useSetSubjectPermission();
  const delSubject = useDeleteSubjectPermission();
  const busy =
    setProject.isPending ||
    delProject.isPending ||
    setCollection.isPending ||
    delCollection.isPending ||
    setSubject.isPending ||
    delSubject.isPending;

  const set = (
    s: Pick<SubjectEntry, "kind" | "id">,
    access: AclAccess,
    opts: { onSuccess?: () => void; onError: (e: unknown) => void },
  ) => {
    if (s.kind === "role") {
      const a = parseAccess(access);
      if (scope === "projects") setProject.mutate({ projectId: id, roleId: s.id, access: a }, opts);
      else setCollection.mutate({ collectionId: id, projectId, roleId: s.id, access: a }, opts);
    } else {
      setSubject.mutate({ scope, id, projectId, kind: s.kind, subjectId: s.id, access }, opts);
    }
  };
  const remove = (
    s: Pick<SubjectEntry, "kind" | "id">,
    opts: { onSuccess?: () => void; onError: (e: unknown) => void },
  ) => {
    if (s.kind === "role") {
      if (scope === "projects") delProject.mutate({ projectId: id, roleId: s.id }, opts);
      else delCollection.mutate({ collectionId: id, projectId, roleId: s.id }, opts);
    } else {
      delSubject.mutate({ scope, id, projectId, kind: s.kind, subjectId: s.id }, opts);
    }
  };
  return { set, remove, busy };
}

export function ProjectPermissionsTab({ projectId }: { projectId: number }) {
  const perms = useProjectPermissions(projectId);
  const m = useEntryMutations("projects", projectId, projectId);

  if (!perms.data) return <PermissionsState query={perms} />;
  const entries = projectEntries(perms.data);
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-1">
        <p className="text-muted-foreground text-sm">
          Give access to roles, single users or groups. The owner and admins always have full
          access; renaming and deleting the project stay with them.
        </p>
        <AccessLegend />
      </div>
      {entries.length === 0 ? (
        <p className="text-muted-foreground text-sm">
          No one else yet: only the owner and admins see it.
        </p>
      ) : (
        <ul className="divide-y">
          {entries.map((e) => (
            <EntryRow
              key={subjectKey(e)}
              entry={e}
              busy={m.busy}
              onAccess={(access) =>
                m.set(e, access, { onError: toastError(`Could not change ${e.name}.`) })
              }
              onRemove={() =>
                m.remove(e, {
                  onSuccess: () => toast.success(`Removed ${e.name}`),
                  onError: toastError(`Could not remove ${e.name}.`),
                })
              }
            />
          ))}
        </ul>
      )}
      <AddEntryForm
        roles={unboundRoles(perms.data.roles, perms.data.bindings)}
        exclude={entries}
        busy={m.busy}
        submitLabel="Add"
        emptyText=""
        onAdd={(s, access, done) =>
          m.set(s, access, { onSuccess: done, onError: toastError(`Could not add ${s.name}.`) })
        }
      />
      <p className="text-muted-foreground text-xs">
        Removing an entry also removes its overrides on this project's collections.
      </p>
    </div>
  );
}

export function CollectionPermissionsTab({
  collectionId,
  project,
}: {
  collectionId: number;
  project: Project;
}) {
  const perms = useCollectionPermissions(collectionId);
  const m = useEntryMutations("collections", collectionId, project.id);

  if (!perms.data) return <PermissionsState query={perms} />;
  const { inherited, overrides } = collectionEntries(perms.data);
  const rows = collectionAccessRows(inherited, overrides);
  const inheritedOf = new Map(rows.map((r) => [subjectKey(r), r.inherited]));
  const candidates = withoutEntries(
    inherited.filter((e) => e.kind !== "role"),
    overrides,
  );
  const roles = unboundRoles(perms.data.roles, perms.data.overrides);

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col gap-2">
        <h3 className="font-medium text-sm">Inherited from project</h3>
        {rows.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            “{project.name}” has no roles, users or groups: only its owner and admins have access.
          </p>
        ) : (
          <ul className="divide-y">
            {rows.map((r) => (
              <li key={subjectKey(r)} className="flex items-center gap-2 py-1.5">
                <EntryName
                  entry={r}
                  hint={`from project “${project.name}”${
                    r.override ? ` · overridden here: ${accessLabel(r.override)}` : ""
                  }`}
                />
                <span className={cn("text-sm", r.override && "text-muted-foreground line-through")}>
                  {accessLabel(r.inherited)}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="flex flex-col gap-2">
        <h3 className="font-medium text-sm">Overrides on this collection</h3>
        <p className="text-muted-foreground text-xs">
          An override replaces a role's, user's or group's project access inside this collection and
          its folders. It can narrow it (e.g. Write → View) or widen it (e.g. Read → Write). Only
          subjects with a project entry can have one.
        </p>
        <AccessLegend />
        {overrides.length > 0 && (
          <ul className="divide-y">
            {overrides.map((o) => {
              const from = inheritedOf.get(subjectKey(o));
              const cmp = from ? compareAccess(from, o.access) : 0;
              const hint = from
                ? `Project: ${accessLabel(from)}${cmp < 0 ? " · narrowed" : cmp > 0 ? " · widened" : ""}`
                : undefined;
              return (
                <EntryRow
                  key={subjectKey(o)}
                  entry={o}
                  hint={hint}
                  busy={m.busy}
                  onAccess={(access) =>
                    m.set(o, access, { onError: toastError(`Could not change ${o.name}.`) })
                  }
                  onRemove={() =>
                    m.remove(o, {
                      onSuccess: () => toast.success(`${o.name} inherits the project again`),
                      onError: toastError(`Could not remove the override of ${o.name}.`),
                    })
                  }
                />
              );
            })}
          </ul>
        )}
        <AddEntryForm
          roles={roles}
          candidates={candidates}
          exclude={overrides}
          busy={m.busy}
          submitLabel="Add override"
          emptyText={
            inherited.length === 0
              ? "Give a role, user or group access to the project first (project Settings → Permissions)."
              : "Every project entry has an override already."
          }
          onAdd={(s, access, done) =>
            m.set(s, access, {
              onSuccess: done,
              onError: toastError("Could not add the override."),
            })
          }
        />
      </section>
    </div>
  );
}
