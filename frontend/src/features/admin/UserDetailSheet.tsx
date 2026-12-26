import { BadgeCheckIcon, KeyRoundIcon, LogOutIcon, ShieldQuestionIcon } from "lucide-react";
import { type ReactNode, useState } from "react";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { scopeText } from "@/features/settings/api-keys";
import { logDetails, logLabel } from "@/features/settings/log-labels";
import { useLogs } from "@/lib/api/account";
import { useAdminUserSessions, useRevokeUserSession } from "@/lib/api/admin";
import { useAdminUserDetail } from "@/lib/api/admin-users";
import { useAdminRevokeApiKey, useAdminUserApiKeys } from "@/lib/api/api-keys";
import { apiErrorMessage } from "@/lib/api/errors";
import { useAdminRevokeOAuthGrant, useAdminUserOAuthGrants } from "@/lib/api/oauth-apps";
import { usePreferences } from "@/lib/api/preferences";
import type { AdminUser } from "@/lib/api/types";
import { authMethodLabel } from "@/lib/auth-methods";
import { formatDateTime } from "@/lib/datetime";
import { EffectiveAccessDialog } from "./EffectiveAccessDialog";

/** How many of the user's own log entries the sheet shows. */
const LOG_ENTRIES = 20;

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2">
      <h3 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{title}</h3>
      {children}
    </section>
  );
}

function Empty({ children }: { children: ReactNode }) {
  return <p className="text-muted-foreground text-sm">{children}</p>;
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-3 text-sm">
      <span className="text-muted-foreground">{label}</span>
      <span className="text-right">{children}</span>
    </div>
  );
}

/**
 * Admin → Users detail: roles, groups, owned projects, sign-in methods,
 * sessions and the user's latest log entries (v6.0.0).
 */
export function UserDetailSheet({
  user,
  open,
  onOpenChange,
  onSignOutEverywhere,
}: {
  user: AdminUser;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Opens the "Sign out everywhere" confirmation. */
  onSignOutEverywhere: () => void;
}) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full gap-0 overflow-y-auto sm:max-w-lg">
        <SheetHeader>
          <SheetTitle className="flex items-center gap-2">
            {user.username}
            {user.disabled ? (
              <Badge variant="destructive">Disabled</Badge>
            ) : (
              <Badge variant="outline">Active</Badge>
            )}
          </SheetTitle>
          <SheetDescription>
            {[user.display_name !== user.username && user.display_name, user.email]
              .filter(Boolean)
              .join(" · ") || "No display name or email"}
          </SheetDescription>
        </SheetHeader>
        {open && <DetailBody user={user} onSignOutEverywhere={onSignOutEverywhere} />}
      </SheetContent>
    </Sheet>
  );
}

function DetailBody({
  user,
  onSignOutEverywhere,
}: {
  user: AdminUser;
  onSignOutEverywhere: () => void;
}) {
  const prefs = usePreferences().data;
  const detail = useAdminUserDetail(user.id);
  const sessions = useAdminUserSessions(user.id);
  const revoke = useRevokeUserSession();
  const logs = useLogs("admin", { user_id: user.id });
  const entries = logs.data?.pages.flatMap((p) => p.items).slice(0, LOG_ENTRIES) ?? [];
  const [checkingAccess, setCheckingAccess] = useState(false);

  return (
    <div className="flex flex-col gap-6 px-4 pb-6">
      <Section title="Account">
        <Row label="Created">{formatDateTime(user.created_at, prefs)}</Row>
        <Row label="Last sign-in">
          {user.last_login_at ? formatDateTime(user.last_login_at, prefs) : "Never"}
        </Row>
        <Row label="Roles">
          <span className="inline-flex flex-wrap justify-end gap-1">
            {user.roles.length === 0
              ? "None"
              : user.roles.map((r) => (
                  <Badge key={r.id} variant={r.name === "admin" ? "default" : "secondary"}>
                    {r.name}
                  </Badge>
                ))}
          </span>
        </Row>
        <Button
          variant="outline"
          size="sm"
          className="self-start"
          onClick={() => setCheckingAccess(true)}
        >
          <ShieldQuestionIcon />
          Check access…
        </Button>
        <EffectiveAccessDialog
          open={checkingAccess}
          onOpenChange={setCheckingAccess}
          user={{ id: user.id, name: user.display_name || user.username }}
        />
      </Section>

      {detail.isPending ? (
        <Skeleton className="h-32" />
      ) : detail.isError ? (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(detail.error, "Could not load the details.")}
        </p>
      ) : (
        <>
          <Section title="Groups">
            {detail.data.groups.length === 0 ? (
              <Empty>Not in any group.</Empty>
            ) : (
              <div className="flex flex-wrap gap-1">
                {detail.data.groups.map((g) => (
                  <Badge
                    key={g.id}
                    variant="secondary"
                    title={g.source ? "Synced from SSO" : undefined}
                  >
                    {g.name}
                    {g.source && <span className="text-muted-foreground"> · SSO</span>}
                  </Badge>
                ))}
              </div>
            )}
          </Section>

          <Section title={`Owned projects (${detail.data.projects.length})`}>
            {detail.data.projects.length === 0 ? (
              <Empty>Owns no projects.</Empty>
            ) : (
              <ul className="flex flex-col gap-1 text-sm">
                {detail.data.projects.map((p) => (
                  <li key={p.id} className="truncate">
                    {p.name}
                  </li>
                ))}
              </ul>
            )}
          </Section>

          <Section title="Sign-in methods">
            <Row label="Password">
              {user.has_password
                ? user.must_change_password
                  ? "Set · must change"
                  : "Set"
                : "None"}
            </Row>
            <Row label="Email">
              {user.email ? (
                <span className="inline-flex items-center gap-1">
                  {user.email_verified ? (
                    <>
                      <BadgeCheckIcon className="size-3.5 text-emerald-600 dark:text-emerald-500" />
                      Verified
                    </>
                  ) : (
                    "Not verified"
                  )}
                </span>
              ) : (
                "None"
              )}
            </Row>
            <Row label="Passkeys">{detail.data.passkeys}</Row>
            <Row label="Two-factor">{user.totp_enabled ? "On" : "Off"}</Row>
            <Row label="Linked accounts">
              {detail.data.identities.length === 0
                ? "None"
                : detail.data.identities
                    .map((i) => i.label + (i.email ? ` (${i.email})` : ""))
                    .join(", ")}
            </Row>
          </Section>
        </>
      )}

      <Section title="Sessions">
        {sessions.isPending ? (
          <Skeleton className="h-14" />
        ) : sessions.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(sessions.error, "Could not load sessions.")}
          </p>
        ) : sessions.data.length === 0 ? (
          <Empty>No active sessions.</Empty>
        ) : (
          <>
            <ul className="flex flex-col divide-y rounded-lg border">
              {sessions.data.map((s) => (
                <li key={s.id} className="flex items-center gap-3 px-3 py-2">
                  <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span className="flex items-center gap-2 text-sm">
                      {s.browser || "Unknown browser"} on {s.os || "unknown OS"}
                      {s.current && <Badge variant="secondary">This session</Badge>}
                    </span>
                    <span className="truncate text-muted-foreground text-xs">
                      {authMethodLabel(s.method)} · {s.ip || "unknown IP"} · last active{" "}
                      {formatDateTime(s.last_seen_at, prefs)}
                    </span>
                  </div>
                  {!s.current && (
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={revoke.isPending}
                      onClick={() =>
                        revoke.mutate(
                          { userId: user.id, sessionId: s.id },
                          {
                            onSuccess: () => toast.success("Session revoked"),
                            onError: (e) =>
                              toast.error(apiErrorMessage(e, "Could not revoke the session.")),
                          },
                        )
                      }
                    >
                      Revoke
                    </Button>
                  )}
                </li>
              ))}
            </ul>
            <Button
              variant="outline"
              size="sm"
              className="self-start"
              onClick={onSignOutEverywhere}
            >
              <LogOutIcon /> Sign out everywhere
            </Button>
          </>
        )}
      </Section>

      <ApiKeysSection userId={user.id} />
      <AuthorizedAppsSection userId={user.id} />

      <Section title="Recent activity">
        {logs.isPending ? (
          <Skeleton className="h-24" />
        ) : logs.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(logs.error, "Could not load the log.")}
          </p>
        ) : entries.length === 0 ? (
          <Empty>No activity yet.</Empty>
        ) : (
          <ul className="flex flex-col gap-2">
            {entries.map((e) => {
              const details = logDetails(e);
              return (
                <li key={e.id} className="flex flex-col text-sm">
                  <span className="flex items-center gap-1.5">
                    {e.category === "auth" && e.action.startsWith("login") && (
                      <KeyRoundIcon className="size-3.5 text-muted-foreground" />
                    )}
                    {logLabel(e)}
                  </span>
                  <span className="text-muted-foreground text-xs">
                    {formatDateTime(e.created_at, prefs)}
                    {details && ` · ${details}`}
                  </span>
                </li>
              );
            })}
          </ul>
        )}
      </Section>
    </div>
  );
}

/** The user's API keys (never the keys themselves), with Revoke. */
function ApiKeysSection({ userId }: { userId: number }) {
  const prefs = usePreferences().data;
  const keys = useAdminUserApiKeys(userId);
  const revoke = useAdminRevokeApiKey();
  return (
    <Section title="API keys">
      {keys.isPending ? (
        <Skeleton className="h-14" />
      ) : keys.isError ? (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(keys.error, "Could not load API keys.")}
        </p>
      ) : keys.data.length === 0 ? (
        <Empty>No API keys.</Empty>
      ) : (
        <ul className="flex flex-col divide-y rounded-lg border">
          {keys.data.map((k) => (
            <li key={k.id} className="flex items-center gap-3 px-3 py-2">
              <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                <span className="flex flex-wrap items-center gap-2 text-sm">
                  <span className="break-words">{k.name}</span>
                  <code className="text-muted-foreground text-xs">bdk_{k.prefix}_…</code>
                  {k.expired && <Badge variant="destructive">Expired</Badge>}
                </span>
                <span className="text-muted-foreground text-xs">
                  {k.scopes.map(scopeText).join(", ")}
                </span>
                <span className="text-muted-foreground text-xs">
                  {k.last_used_at
                    ? `Last used ${formatDateTime(k.last_used_at, prefs)}`
                    : "Never used"}{" "}
                  · {k.expires_at ? `expires ${formatDateTime(k.expires_at, prefs)}` : "no expiry"}
                </span>
              </div>
              <Button
                variant="outline"
                size="sm"
                disabled={revoke.isPending}
                onClick={() =>
                  revoke.mutate(
                    { userId, keyId: k.id },
                    {
                      onSuccess: () => toast.success("API key revoked"),
                      onError: (e) => toast.error(apiErrorMessage(e, "Could not revoke the key.")),
                    },
                  )
                }
              >
                Revoke
              </Button>
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}

/** The OAuth apps the user allowed, with Revoke; nothing while there are none. */
function AuthorizedAppsSection({ userId }: { userId: number }) {
  const prefs = usePreferences().data;
  const grants = useAdminUserOAuthGrants(userId);
  const revoke = useAdminRevokeOAuthGrant();
  if (grants.isError) {
    return (
      <Section title="Authorized apps">
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(grants.error, "Could not load the authorized apps.")}
        </p>
      </Section>
    );
  }
  if (!grants.data?.length) return null;
  return (
    <Section title="Authorized apps">
      <ul className="flex flex-col divide-y rounded-lg border">
        {grants.data.map((g) => (
          <li key={g.id} className="flex items-center gap-3 px-3 py-2">
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="break-words text-sm">{g.app.name}</span>
              <span className="text-muted-foreground text-xs">
                {g.scopes.map(scopeText).join(", ")}
              </span>
              <span className="text-muted-foreground text-xs">
                {g.last_used_at
                  ? `Last used ${formatDateTime(g.last_used_at, prefs)}`
                  : "Never used"}
              </span>
            </div>
            <Button
              variant="outline"
              size="sm"
              disabled={revoke.isPending}
              aria-label={`Revoke access of ${g.app.name}`}
              onClick={() =>
                revoke.mutate(
                  { appId: g.app.id, grantId: g.id, userId },
                  {
                    onSuccess: () => toast.success("Access revoked"),
                    onError: (e) => toast.error(apiErrorMessage(e, "Could not revoke the access.")),
                  },
                )
              }
            >
              Revoke
            </Button>
          </li>
        ))}
      </ul>
    </Section>
  );
}
