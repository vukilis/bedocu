import { useQuery, useQueryClient } from "@tanstack/react-query";
import { BadgeCheckIcon, CloudIcon, KeyRoundIcon, MailWarningIcon } from "lucide-react";
import { type FormEvent, useEffect, useId, useState } from "react";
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
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ProviderIcon } from "@/features/auth/provider-icons";
import { externalSignInMessage } from "@/features/auth/sign-in-errors";
import {
  useAddPasskey,
  useChangePassword,
  useConfirmEmailVerification,
  useDeletePasskey,
  useMyIdentities,
  useMyPasskeys,
  useRenamePasskey,
  useSendEmailVerification,
  useUnlinkIdentity,
  useUpdateProfile,
} from "@/lib/api/account";
import {
  authMethodsQueryOptions,
  lastAuthProvider,
  normalizeCode,
  rememberAuthProvider,
  takeLinkError,
  useMe,
} from "@/lib/api/auth";
import { useClientConfig } from "@/lib/api/config";
import { queryKeys } from "@/lib/api/keys";
import { usePreferences } from "@/lib/api/preferences";
import { useMyTotp } from "@/lib/api/totp";
import type { Identity, Passkey, User } from "@/lib/api/types";
import { formatDate } from "@/lib/datetime";
import { defaultPasskeyName, isCancelError, isPasskeySupported } from "@/lib/webauthn";
import { FormError } from "./FormError";
import {
  identityLabel,
  linkableProviders,
  type MethodState,
  type MethodTarget,
  methodState,
  totpState,
} from "./sign-in-methods";
import { TOTP_CARD_ID, TotpCard } from "./TotpCard";

/** Ids of the cards the Sign-in methods overview jumps to. */
const CARD_ID: Record<MethodTarget, string> = {
  email: "security-email",
  password: "security-password",
  passkeys: "security-passkeys",
  totp: TOTP_CARD_ID,
};

/** Scrolls to a card and focuses its first visible input. */
function jumpTo(target: MethodTarget) {
  const card = document.getElementById(CARD_ID[target]);
  if (!card) return;
  card.scrollIntoView({ behavior: "smooth", block: "start" });
  card
    .querySelector<HTMLInputElement>("input:not([hidden]):not([type=hidden])")
    ?.focus({ preventScroll: true });
}

/**
 * Settings → Security (decided 2026-12-13): the sign-in methods this
 * instance offers with this account's state, the email address with its
 * verification, and the password.
 */
export function SecurityPanel() {
  const user = useMe().data;
  const qc = useQueryClient();
  // A failed SSO link comes back here through /login/done (read once).
  const [linkError] = useState(takeLinkError);
  // Coming back from a link: the identities changed behind the cache's back.
  useEffect(() => {
    void qc.invalidateQueries({ queryKey: queryKeys.myIdentities });
  }, [qc]);
  const passkeyOffered =
    useQuery(authMethodsQueryOptions).data?.methods.some((m) => m.id === "passkey") ?? false;
  if (!user) return null;
  return (
    <div className="flex flex-col gap-6">
      <SignInMethodsCard user={user} passkeyOffered={passkeyOffered} />
      {/* Remount after a save so the form shows the stored (trimmed) value. */}
      <EmailCard key={user.email} user={user} />
      <PasswordCard hasPassword={user.has_password} />
      <TotpCard />
      {passkeyOffered && <PasskeysCard />}
      <LinkedAccountsCard linkError={linkError} />
    </div>
  );
}

const TONE: Record<MethodState["tone"], string> = {
  ready: "text-emerald-600 dark:text-emerald-500",
  action: "text-amber-600 dark:text-amber-500",
  unavailable: "text-muted-foreground",
};

function SignInMethodsCard({ user, passkeyOffered }: { user: User; passkeyOffered: boolean }) {
  const methods = useQuery(authMethodsQueryOptions);
  const identities = useMyIdentities().data;
  const passkeys = useMyPasskeys(passkeyOffered).data?.length;
  const totp = useMyTotp().data;
  if (methods.isPending) return null;
  return (
    <Card>
      <CardHeader>
        <CardTitle>Sign-in methods</CardTitle>
        <CardDescription>
          Your administrator chooses which sign-in methods this instance offers.
        </CardDescription>
      </CardHeader>
      <CardContent>
        {methods.isError ? (
          <p className="text-muted-foreground text-sm">Could not load the sign-in methods.</p>
        ) : methods.data.methods.length === 0 ? (
          <p className="text-muted-foreground text-sm">No sign-in method is configured.</p>
        ) : (
          <ul className="divide-y">
            {methods.data.methods.map((m) => (
              <MethodRow
                key={m.id}
                state={methodState(m.id, { ...user, passkeys }, identities, m.label)}
              />
            ))}
            <MethodRow state={totpState(totp)} />
          </ul>
        )}
      </CardContent>
    </Card>
  );
}

function MethodRow({ state }: { state: MethodState }) {
  const { action } = state;
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-1 py-2.5">
      <div className="flex min-w-0 flex-1 flex-col">
        <span className="font-medium text-sm">{state.label}</span>
        <span className={`break-all text-xs ${TONE[state.tone]}`}>{state.state}</span>
      </div>
      {action &&
        ("href" in action ? (
          // A full-page flow (SSO), back to this tab through /login/done.
          <Button asChild variant="outline" size="sm">
            <a href={action.href} onClick={() => rememberAuthProvider(state.label)}>
              {action.label}
            </a>
          </Button>
        ) : (
          <Button type="button" variant="outline" size="sm" onClick={() => jumpTo(action.target)}>
            {action.label}
          </Button>
        ))}
    </li>
  );
}

function EmailCard({ user }: { user: User }) {
  const id = useId();
  const update = useUpdateProfile();
  const [email, setEmail] = useState(user.email);
  const changed = email.trim() !== user.email;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    update.mutate({ email: email.trim() }, { onSuccess: () => toast.success("Email saved") });
  };

  return (
    <Card id={CARD_ID.email} className="scroll-mt-4">
      <form onSubmit={submit} className="flex flex-col gap-6">
        <CardHeader>
          <CardTitle>Email</CardTitle>
          <CardDescription>
            A verified email can sign in with a code or link, when the server allows it. Changing it
            needs a new verification.
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-2">
          <Label htmlFor={`${id}-email`}>Email</Label>
          <Input
            id={`${id}-email`}
            type="email"
            value={email}
            autoComplete="email"
            maxLength={254}
            placeholder="Optional"
            onChange={(e) => setEmail(e.target.value)}
          />
          {/* Status of the stored address; hidden while it is being edited. */}
          {user.email && !changed && <EmailVerification user={user} />}
          <FormError error={update.error} fallback="Could not save the email." />
        </CardContent>
        <CardFooter className="justify-end gap-2">
          {changed && (
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                setEmail(user.email);
                update.reset();
              }}
            >
              Cancel
            </Button>
          )}
          <Button type="submit" disabled={!changed || update.isPending}>
            {update.isPending ? "Saving…" : "Save email"}
          </Button>
        </CardFooter>
      </form>
    </Card>
  );
}

/** "Verified", or "Not verified" with a button that mails a code to confirm. */
function EmailVerification({ user }: { user: User }) {
  const id = useId();
  const send = useSendEmailVerification();
  const confirm = useConfirmEmailVerification();
  const [sent, setSent] = useState(false);
  const [code, setCode] = useState("");

  if (user.email_verified) {
    return (
      <p className="flex items-center gap-1.5 text-emerald-600 text-sm dark:text-emerald-500">
        <BadgeCheckIcon className="size-4" aria-hidden="true" /> Verified
      </p>
    );
  }

  const sendCode = () =>
    send.mutate(undefined, {
      onSuccess: () => {
        setSent(true);
        setCode("");
        confirm.reset();
        toast.success(`We sent a code to ${user.email}.`);
      },
    });
  const submit = () => {
    if (code.length !== 6 || confirm.isPending) return;
    confirm.mutate(code, { onSuccess: () => toast.success("Email verified") });
  };

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <span className="flex items-center gap-1.5 text-amber-600 text-sm dark:text-amber-500">
          <MailWarningIcon className="size-4" aria-hidden="true" /> Not verified
        </span>
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={send.isPending}
          onClick={sendCode}
        >
          {send.isPending ? "Sending…" : sent ? "Send a new code" : "Verify"}
        </Button>
      </div>
      {sent && (
        <div className="flex flex-wrap items-end gap-2">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-code`} className="text-xs">
              Code from the email
            </Label>
            <Input
              id={`${id}-code`}
              inputMode="numeric"
              autoComplete="one-time-code"
              placeholder="123456"
              autoFocus
              value={code}
              className="w-36 text-center font-mono tracking-[0.3em]"
              onChange={(e) => {
                setCode(normalizeCode(e.target.value));
                confirm.reset();
              }}
              onKeyDown={(e) => {
                // Enter confirms the code instead of saving the email form.
                if (e.key === "Enter") {
                  e.preventDefault();
                  submit();
                }
              }}
            />
          </div>
          <Button
            type="button"
            size="sm"
            className="h-9"
            disabled={code.length !== 6 || confirm.isPending}
            onClick={submit}
          >
            {confirm.isPending ? "Checking…" : "Confirm"}
          </Button>
        </div>
      )}
      <FormError error={send.error} fallback="Could not send the code." />
      <FormError error={confirm.error} fallback="Could not verify the email." />
    </div>
  );
}

/** The Password card: change it, or set a first one (no current password then). */
function PasswordCard({ hasPassword }: { hasPassword: boolean }) {
  const id = useId();
  const minLength = useClientConfig().data?.password_min_length ?? 8;
  const username = useMe().data?.username ?? "";
  const change = useChangePassword();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const [localError, setLocalError] = useState<string | null>(null);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if ([...next].length < minLength) {
      setLocalError(`The new password must be at least ${minLength} characters.`);
      return;
    }
    if (next !== confirm) {
      setLocalError("The new passwords don't match.");
      return;
    }
    setLocalError(null);
    change.mutate(
      { current_password: hasPassword ? current : "", new_password: next },
      {
        onSuccess: () => {
          setCurrent("");
          setNext("");
          setConfirm("");
          toast.success(
            hasPassword
              ? "Password changed. Your other sessions were signed out."
              : "Password set. Your other sessions were signed out.",
          );
        },
      },
    );
  };

  return (
    <Card id={CARD_ID.password} className="scroll-mt-4">
      <form onSubmit={submit} className="flex flex-col gap-6">
        <CardHeader>
          <CardTitle>Password</CardTitle>
          <CardDescription>
            {hasPassword
              ? "Changing your password signs out every other session. This one stays signed in."
              : "Your account has no password yet. Set one to sign in with your username too."}
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-4 sm:grid-cols-2">
          {/* Lets password managers attach the new password to the right account. */}
          <input type="text" autoComplete="username" value={username} readOnly hidden />
          {hasPassword && (
            <div className="flex flex-col gap-2 sm:col-span-2">
              <Label htmlFor={`${id}-current`}>Current password</Label>
              <Input
                id={`${id}-current`}
                type="password"
                value={current}
                autoComplete="current-password"
                required
                onChange={(e) => setCurrent(e.target.value)}
              />
            </div>
          )}
          <div className="flex flex-col gap-2">
            <Label htmlFor={`${id}-new`}>New password</Label>
            <Input
              id={`${id}-new`}
              type="password"
              value={next}
              autoComplete="new-password"
              required
              onChange={(e) => setNext(e.target.value)}
            />
            <p className="text-muted-foreground text-xs">At least {minLength} characters.</p>
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor={`${id}-confirm`}>Confirm new password</Label>
            <Input
              id={`${id}-confirm`}
              type="password"
              value={confirm}
              autoComplete="new-password"
              required
              onChange={(e) => setConfirm(e.target.value)}
            />
          </div>
          <div className="sm:col-span-2">
            {localError ? (
              <p className="text-destructive text-sm" role="alert">
                {localError}
              </p>
            ) : (
              <FormError error={change.error} fallback="Could not change the password." />
            )}
          </div>
        </CardContent>
        <CardFooter className="justify-end">
          <Button
            type="submit"
            disabled={change.isPending || (hasPassword && !current) || !next || !confirm}
          >
            {change.isPending
              ? hasPassword
                ? "Changing…"
                : "Setting…"
              : hasPassword
                ? "Change password"
                : "Set password"}
          </Button>
        </CardFooter>
      </form>
    </Card>
  );
}

/** Longest passkey name the form accepts (the server checks too). */
const PASSKEY_NAME_MAX = 64;

/** Passkeys of this account: add, rename inline, delete with a confirm. */
function PasskeysCard() {
  const id = useId();
  const supported = isPasskeySupported();
  const passkeys = useMyPasskeys();
  const add = useAddPasskey();
  const remove = useDeletePasskey();
  const [name, setName] = useState(() => defaultPasskeyName(navigator.userAgent));
  const [pending, setPending] = useState<Passkey | null>(null);
  const items = passkeys.data ?? [];

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const trimmed = name.trim();
    if (!trimmed || add.isPending) return;
    add.mutate(trimmed, {
      onSuccess: (p) => {
        toast.success(`Passkey "${p.name}" added`);
        setName(defaultPasskeyName(navigator.userAgent));
      },
    });
  };

  return (
    <Card id={CARD_ID.passkeys} className="scroll-mt-4">
      <CardHeader>
        <CardTitle>Passkeys</CardTitle>
        <CardDescription>
          Sign in with your fingerprint, face, screen lock or a security key instead of a password.
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {passkeys.isError ? (
          <p className="text-muted-foreground text-sm">Could not load your passkeys.</p>
        ) : passkeys.isPending ? null : items.length === 0 ? (
          <p className="text-muted-foreground text-sm">No passkeys yet.</p>
        ) : (
          <ul className="divide-y">
            {items.map((p) => (
              <PasskeyRow
                key={p.id}
                passkey={p}
                busy={remove.isPending}
                onDelete={() => {
                  remove.reset();
                  setPending(p);
                }}
              />
            ))}
          </ul>
        )}
        <FormError error={remove.error} fallback="Could not delete the passkey." />
        {supported ? (
          <form onSubmit={submit} className="flex flex-wrap items-end gap-2">
            <div className="flex min-w-48 flex-1 flex-col gap-1.5">
              <Label htmlFor={`${id}-name`}>Name of the new passkey</Label>
              <Input
                id={`${id}-name`}
                value={name}
                maxLength={PASSKEY_NAME_MAX}
                onChange={(e) => {
                  setName(e.target.value);
                  add.reset();
                }}
              />
            </div>
            <Button type="submit" disabled={!name.trim() || add.isPending}>
              <KeyRoundIcon aria-hidden="true" />
              {add.isPending ? "Waiting for the browser…" : "Add passkey"}
            </Button>
          </form>
        ) : (
          <p className="text-muted-foreground text-sm">
            Passkeys are not supported by this browser.
          </p>
        )}
        {add.error && !isCancelError(add.error) ? (
          <FormError error={add.error} fallback="Could not add the passkey." />
        ) : null}
      </CardContent>
      <AlertDialog open={pending !== null} onOpenChange={(open) => !open && setPending(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete passkey "{pending?.name}"?</AlertDialogTitle>
            <AlertDialogDescription>
              It will no longer sign you in. Remove it from your device or password manager too.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (!pending) return;
                const deleted = pending.name;
                remove.mutate(pending.id, {
                  onSuccess: () => toast.success(`Passkey "${deleted}" deleted`),
                });
              }}
            >
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  );
}

/** One passkey: name (renamed inline), dates and a "Synced" badge. */
function PasskeyRow({
  passkey,
  busy,
  onDelete,
}: {
  passkey: Passkey;
  busy: boolean;
  onDelete: () => void;
}) {
  const prefs = usePreferences().data;
  const rename = useRenamePasskey();
  const [editing, setEditing] = useState(false);
  const [name, setName] = useState(passkey.name);
  const fmt = prefs?.date_format ?? "DD.MM.YYYY";

  const cancel = () => {
    setEditing(false);
    setName(passkey.name);
    rename.reset();
  };
  const save = () => {
    const trimmed = name.trim();
    if (!trimmed || rename.isPending) return;
    if (trimmed === passkey.name) {
      cancel();
      return;
    }
    rename.mutate(
      { id: passkey.id, name: trimmed },
      {
        onSuccess: () => {
          setEditing(false);
          toast.success("Passkey renamed");
        },
      },
    );
  };

  return (
    <li className="flex flex-col gap-1 py-2.5">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
        <KeyRoundIcon aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
        {editing ? (
          <Input
            aria-label="Passkey name"
            value={name}
            autoFocus
            maxLength={PASSKEY_NAME_MAX}
            className="h-8 min-w-40 flex-1"
            onChange={(e) => {
              setName(e.target.value);
              rename.reset();
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                save();
              } else if (e.key === "Escape") {
                e.preventDefault();
                cancel();
              }
            }}
          />
        ) : (
          <div className="flex min-w-0 flex-1 flex-col">
            <span className="flex items-center gap-2 font-medium text-sm">
              <span className="truncate">{passkey.name}</span>
              {passkey.backed_up && (
                <Badge variant="secondary" title="Synced across your devices">
                  <CloudIcon aria-hidden="true" />
                  Synced
                </Badge>
              )}
            </span>
            <span className="text-muted-foreground text-xs">
              Added {formatDate(passkey.created_at, fmt)} ·{" "}
              {passkey.last_used_at === null
                ? "never used"
                : `last used ${formatDate(passkey.last_used_at, fmt)}`}
            </span>
          </div>
        )}
        <div className="flex gap-2">
          {editing ? (
            <>
              <Button type="button" variant="ghost" size="sm" onClick={cancel}>
                Cancel
              </Button>
              <Button
                type="button"
                size="sm"
                disabled={!name.trim() || rename.isPending}
                onClick={save}
              >
                {rename.isPending ? "Saving…" : "Save"}
              </Button>
            </>
          ) : (
            <>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => {
                  setName(passkey.name);
                  setEditing(true);
                }}
              >
                Rename
              </Button>
              <Button type="button" variant="outline" size="sm" disabled={busy} onClick={onDelete}>
                Delete
              </Button>
            </>
          )}
        </div>
      </div>
      <FormError error={rename.error} fallback="Could not rename the passkey." />
    </li>
  );
}

/** Linked accounts (SSO providers) that sign in to this account. */
function LinkedAccountsCard({ linkError }: { linkError: string }) {
  const identities = useMyIdentities();
  const methods = useQuery(authMethodsQueryOptions).data?.methods ?? [];
  const unlink = useUnlinkIdentity();
  const prefs = usePreferences().data;
  const [pending, setPending] = useState<Identity | null>(null);
  const items = identities.data ?? [];
  // Only once the identities are known, so a linked one isn't offered again.
  const linkable = identities.data ? linkableProviders(methods, identities.data) : [];

  return (
    <Card>
      <CardHeader>
        <CardTitle>Linked accounts</CardTitle>
        <CardDescription>Accounts from other providers that can sign you in.</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {linkError && (
          <p className="text-destructive text-sm" role="alert">
            {externalSignInMessage(linkError, lastAuthProvider())}
          </p>
        )}
        {identities.isError ? (
          <p className="text-muted-foreground text-sm">Could not load the linked accounts.</p>
        ) : identities.isPending ? null : items.length === 0 ? (
          <p className="text-muted-foreground text-sm">No linked accounts.</p>
        ) : (
          <ul className="divide-y">
            {items.map((i) => (
              <li key={i.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 py-2.5">
                <ProviderIcon template={i.template || i.provider} className="size-4 shrink-0" />
                <div className="flex min-w-0 flex-1 flex-col">
                  <span className="font-medium text-sm">{identityLabel(i)}</span>
                  <span className="break-all text-muted-foreground text-xs">
                    {i.email ? `${i.email} · ` : ""}linked{" "}
                    {formatDate(i.created_at, prefs?.date_format ?? "DD.MM.YYYY")}
                  </span>
                </div>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={unlink.isPending}
                  onClick={() => {
                    unlink.reset();
                    setPending(i);
                  }}
                >
                  Unlink
                </Button>
              </li>
            ))}
          </ul>
        )}
        <FormError error={unlink.error} fallback="Could not unlink the account." />
        {linkable.length > 0 && (
          <div className="flex flex-wrap gap-2">
            {linkable.map((p) => (
              // A full-page flow, back to this tab through /login/done.
              <Button key={p.id} asChild variant="outline" size="sm">
                <a href={p.href} onClick={() => rememberAuthProvider(p.label)}>
                  <ProviderIcon template={p.template} />
                  {`Link ${p.label}`}
                </a>
              </Button>
            ))}
          </div>
        )}
      </CardContent>
      <AlertDialog open={pending !== null} onOpenChange={(open) => !open && setPending(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Unlink {pending ? identityLabel(pending) : ""}?</AlertDialogTitle>
            <AlertDialogDescription>
              {pending?.email || "This account"} will no longer sign you in. You can link it again
              later.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (!pending) return;
                unlink.mutate(pending.id, {
                  onSuccess: () => toast.success(`${identityLabel(pending)} unlinked`),
                });
              }}
            >
              Unlink
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  );
}
