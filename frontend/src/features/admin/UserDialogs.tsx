import { CopyIcon, RefreshCwIcon } from "lucide-react";
import { type FormEvent, useId, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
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
  useAdminRoles,
  useCreateUser,
  useResetUserPassword,
  useSetUserRoles,
  useUpdateUser,
} from "@/lib/api/admin";
import { isApiError } from "@/lib/api/client";
import { apiErrorMessage } from "@/lib/api/errors";
import type { AdminUser } from "@/lib/api/types";
import { generatePassword } from "./password";

const USER_ROLE_ID = 2;

interface DialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

function FormError({ error, fallback }: { error: unknown; fallback: string }) {
  if (!error) return null;
  return (
    <p className="text-destructive text-sm" role="alert">
      {apiErrorMessage(error, fallback)}
    </p>
  );
}

/** "Ask for a new password" checkbox (v6.0.0). */
function MustChangeField({
  checked,
  onChange,
  hint,
}: {
  checked: boolean;
  onChange: (v: boolean) => void;
  hint: string;
}) {
  const id = useId();
  return (
    <div className="flex items-start gap-2">
      <Checkbox id={id} checked={checked} onCheckedChange={(c) => onChange(c === true)} />
      <Label htmlFor={id} className="flex flex-col items-start gap-0.5 font-normal">
        <span className="font-medium">Require a new password</span>
        <span className="text-muted-foreground text-xs">{hint}</span>
      </Label>
    </div>
  );
}

/** Checkbox list of every role. */
function RolePicker({
  value,
  onChange,
}: {
  value: readonly number[];
  onChange: (ids: number[]) => void;
}) {
  const roles = useAdminRoles();
  const id = useId();
  if (roles.isPending) return <p className="text-muted-foreground text-sm">Loading roles…</p>;
  if (roles.isError) return <FormError error={roles.error} fallback="Could not load roles." />;
  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-2 font-medium text-sm">Roles</legend>
      {roles.data.map((r) => {
        const cid = `${id}-${r.id}`;
        return (
          <div key={r.id} className="flex items-start gap-2">
            <Checkbox
              id={cid}
              checked={value.includes(r.id)}
              onCheckedChange={(c) =>
                onChange(c === true ? [...value, r.id] : value.filter((v) => v !== r.id))
              }
            />
            <Label htmlFor={cid} className="flex flex-col items-start gap-0.5 font-normal">
              <span className="font-medium">{r.name}</span>
              {r.description && (
                <span className="text-muted-foreground text-xs">{r.description}</span>
              )}
            </Label>
          </div>
        );
      })}
    </fieldset>
  );
}

/** Password input with "generate" and "copy" buttons (for temporary passwords). */
function TempPasswordField({
  id,
  value,
  onChange,
}: {
  id: string;
  value: string;
  onChange: (v: string) => void;
}) {
  return (
    <div className="flex gap-2">
      <Input
        id={id}
        value={value}
        autoComplete="new-password"
        spellCheck={false}
        className="font-mono"
        onChange={(e) => onChange(e.target.value)}
      />
      <Button
        type="button"
        variant="outline"
        size="icon"
        aria-label="Generate password"
        title="Generate password"
        onClick={() => onChange(generatePassword())}
      >
        <RefreshCwIcon />
      </Button>
      <Button
        type="button"
        variant="outline"
        size="icon"
        aria-label="Copy password"
        title="Copy password"
        disabled={!value}
        onClick={() =>
          navigator.clipboard.writeText(value).then(
            () => toast.success("Password copied"),
            () => toast.error("Could not copy the password."),
          )
        }
      >
        <CopyIcon />
      </Button>
    </div>
  );
}

export function CreateUserDialog({ open, onOpenChange }: DialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        {open && <CreateUserForm onDone={() => onOpenChange(false)} />}
      </DialogContent>
    </Dialog>
  );
}

function CreateUserForm({ onDone }: { onDone: () => void }) {
  const id = useId();
  const [username, setUsername] = useState("");
  const [email, setEmail] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [password, setPassword] = useState(() => generatePassword());
  const [roleIds, setRoleIds] = useState<number[]>([USER_ROLE_ID]);
  const [mustChange, setMustChange] = useState(true);
  const create = useCreateUser();

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    create.mutate(
      {
        username: username.trim(),
        email: email.trim(),
        display_name: displayName.trim(),
        password,
        role_ids: roleIds,
        must_change_password: mustChange,
      },
      {
        onSuccess: (u) => {
          toast.success(`Created ${u.username}. Share the temporary password with them.`);
          onDone();
        },
      },
    );
  }

  return (
    <form className="flex flex-col gap-4" onSubmit={onSubmit}>
      <DialogHeader>
        <DialogTitle>New user</DialogTitle>
        <DialogDescription>
          Give the user their temporary password, or create the account and send an invite by email
          from its menu.
        </DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-u`}>Username</Label>
        <Input
          id={`${id}-u`}
          value={username}
          maxLength={32}
          autoFocus
          autoComplete="off"
          onChange={(e) => setUsername(e.target.value)}
        />
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="flex flex-col gap-2">
          <Label htmlFor={`${id}-e`}>Email (optional)</Label>
          <Input
            id={`${id}-e`}
            type="email"
            value={email}
            maxLength={254}
            onChange={(e) => setEmail(e.target.value)}
          />
        </div>
        <div className="flex flex-col gap-2">
          <Label htmlFor={`${id}-d`}>Display name (optional)</Label>
          <Input
            id={`${id}-d`}
            value={displayName}
            maxLength={100}
            onChange={(e) => setDisplayName(e.target.value)}
          />
        </div>
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-p`}>Temporary password</Label>
        <TempPasswordField id={`${id}-p`} value={password} onChange={setPassword} />
      </div>
      <MustChangeField
        checked={mustChange}
        onChange={setMustChange}
        hint="They must replace the temporary password before they can use bedocu."
      />
      <RolePicker value={roleIds} onChange={setRoleIds} />
      <FormError error={create.error} fallback="Could not create the user." />
      <DialogFooter>
        <Button type="submit" disabled={!username.trim() || !password || create.isPending}>
          {create.isPending ? "Creating…" : "Create user"}
        </Button>
      </DialogFooter>
    </form>
  );
}

export function EditRolesDialog({ user, open, onOpenChange }: DialogProps & { user: AdminUser }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-sm">
        {open && <EditRolesForm user={user} onDone={() => onOpenChange(false)} />}
      </DialogContent>
    </Dialog>
  );
}

function EditRolesForm({ user, onDone }: { user: AdminUser; onDone: () => void }) {
  const [roleIds, setRoleIds] = useState<number[]>(() => user.roles.map((r) => r.id));
  const setRoles = useSetUserRoles();
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        setRoles.mutate(
          { id: user.id, roleIds },
          {
            onSuccess: () => {
              toast.success(`Roles of ${user.username} updated`);
              onDone();
            },
          },
        );
      }}
    >
      <DialogHeader>
        <DialogTitle>Roles of {user.username}</DialogTitle>
        <DialogDescription>
          Custom roles grant access to the projects bound to them (Roles tab).
        </DialogDescription>
      </DialogHeader>
      <RolePicker value={roleIds} onChange={setRoleIds} />
      <FormError error={setRoles.error} fallback="Could not update the roles." />
      <DialogFooter>
        <Button type="submit" disabled={setRoles.isPending}>
          {setRoles.isPending ? "Saving…" : "Save"}
        </Button>
      </DialogFooter>
    </form>
  );
}

export function EditUserDialog({
  user,
  open,
  onOpenChange,
  onResetTotp,
}: DialogProps & {
  user: AdminUser;
  /** Opens the "Reset two-factor" confirmation (shown while it is on). */
  onResetTotp: () => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        {open && (
          <EditUserForm user={user} onDone={() => onOpenChange(false)} onResetTotp={onResetTotp} />
        )}
      </DialogContent>
    </Dialog>
  );
}

function EditUserForm({
  user,
  onDone,
  onResetTotp,
}: {
  user: AdminUser;
  onDone: () => void;
  onResetTotp: () => void;
}) {
  const id = useId();
  const [email, setEmail] = useState(user.email);
  const [displayName, setDisplayName] = useState(user.display_name);
  const [verified, setVerified] = useState(user.email_verified);
  const [mustChange, setMustChange] = useState(user.must_change_password);
  const update = useUpdateUser();
  // An admin-set email counts as verified, so saving an unverified address
  // unchanged verifies it (e.g. addresses kept from before v5.0.0).
  const emailChanged = email.trim() !== user.email || (email.trim() !== "" && !user.email_verified);
  const nameChanged = displayName.trim() !== user.display_name;
  // Verification by hand applies to the stored address; a changed address
  // is verified by saving it.
  const verifiedChanged = !emailChanged && user.email !== "" && verified !== user.email_verified;
  const mustChangeChanged = user.has_password && mustChange !== user.must_change_password;
  const dirty = emailChanged || nameChanged || verifiedChanged || mustChangeChanged;
  const emailTaken = isApiError(update.error) && update.error.code === "email_taken";

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        update.mutate(
          {
            id: user.id,
            // Only what changed (or an unverified email, to verify it).
            ...(emailChanged && { email: email.trim() }),
            ...(nameChanged && { display_name: displayName.trim() }),
            ...(verifiedChanged && { email_verified: verified }),
            ...(mustChangeChanged && { must_change_password: mustChange }),
          },
          {
            onSuccess: () => {
              toast.success(`Updated ${user.username}`);
              onDone();
            },
          },
        );
      }}
    >
      <DialogHeader>
        <DialogTitle>Edit {user.username}</DialogTitle>
        <DialogDescription>
          An email you set here counts as verified, so it can sign in with a code or link. Leave it
          empty to remove it.
        </DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-e`}>Email</Label>
        <Input
          id={`${id}-e`}
          type="email"
          value={email}
          maxLength={254}
          autoFocus
          autoComplete="off"
          aria-invalid={emailTaken || undefined}
          aria-describedby={emailTaken ? `${id}-e-err` : undefined}
          onChange={(e) => {
            setEmail(e.target.value);
            if (emailTaken) update.reset();
          }}
        />
        {emailTaken && (
          <p id={`${id}-e-err`} className="text-destructive text-sm" role="alert">
            Another account already uses this email.
          </p>
        )}
        {user.email !== "" && email.trim() === user.email && (
          <div className="flex items-center gap-2">
            <Checkbox
              id={`${id}-v`}
              checked={verified}
              onCheckedChange={(c) => setVerified(c === true)}
            />
            <Label htmlFor={`${id}-v`} className="font-normal">
              Email verified
            </Label>
          </div>
        )}
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-d`}>Display name</Label>
        <Input
          id={`${id}-d`}
          value={displayName}
          maxLength={100}
          placeholder={user.username}
          onChange={(e) => setDisplayName(e.target.value)}
        />
      </div>
      <div className="flex items-center justify-between gap-2 rounded-md border px-3 py-2 text-sm">
        <span>
          Two-factor:{" "}
          <span className={user.totp_enabled ? "font-medium" : "text-muted-foreground"}>
            {user.totp_enabled ? "on" : "off"}
          </span>
        </span>
        {user.totp_enabled && (
          <Button type="button" variant="outline" size="sm" onClick={onResetTotp}>
            Reset two-factor
          </Button>
        )}
      </div>
      {user.has_password && (
        <MustChangeField
          checked={mustChange}
          onChange={setMustChange}
          hint="Until they set a new password they can only change it or sign out."
        />
      )}
      {!emailTaken && <FormError error={update.error} fallback="Could not update the user." />}
      <DialogFooter>
        <Button type="submit" disabled={!dirty || update.isPending}>
          {update.isPending ? "Saving…" : "Save"}
        </Button>
      </DialogFooter>
    </form>
  );
}

export function ResetPasswordDialog({
  user,
  isSelf,
  open,
  onOpenChange,
}: DialogProps & { user: AdminUser; isSelf: boolean }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-sm">
        {open && (
          <ResetPasswordForm user={user} isSelf={isSelf} onDone={() => onOpenChange(false)} />
        )}
      </DialogContent>
    </Dialog>
  );
}

function ResetPasswordForm({
  user,
  isSelf,
  onDone,
}: {
  user: AdminUser;
  isSelf: boolean;
  onDone: () => void;
}) {
  const id = useId();
  const [password, setPassword] = useState(() => generatePassword());
  const [mustChange, setMustChange] = useState(!isSelf);
  const reset = useResetUserPassword();
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        reset.mutate(
          { id: user.id, password, mustChangePassword: mustChange },
          {
            onSuccess: () => {
              toast.success(`Password of ${user.username} reset`);
              onDone();
            },
          },
        );
      }}
    >
      <DialogHeader>
        <DialogTitle>Reset password of {user.username}</DialogTitle>
        <DialogDescription>
          {isSelf
            ? "Your other sessions are signed out; this one stays."
            : "They are signed out everywhere and must sign in with the new password."}
        </DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-2">
        <Label htmlFor={id}>New temporary password</Label>
        <TempPasswordField id={id} value={password} onChange={setPassword} />
      </div>
      <MustChangeField
        checked={mustChange}
        onChange={setMustChange}
        hint="They must replace this password before they can use bedocu."
      />
      <FormError error={reset.error} fallback="Could not reset the password." />
      <DialogFooter>
        <Button type="submit" disabled={!password || reset.isPending}>
          {reset.isPending ? "Saving…" : "Reset password"}
        </Button>
      </DialogFooter>
    </form>
  );
}
