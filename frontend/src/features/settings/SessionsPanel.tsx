import { LogOutIcon, MonitorIcon, SmartphoneIcon } from "lucide-react";
import { toast } from "sonner";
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
import { Skeleton } from "@/components/ui/skeleton";
import { useMySessions, useRevokeMySession, useRevokeOtherSessions } from "@/lib/api/account";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import type { Session } from "@/lib/api/types";
import { authMethodLabel } from "@/lib/auth-methods";
import { formatDateTime, formatRelative } from "@/lib/datetime";

const MOBILE_OS = /android|ios|iphone|ipad/i;

export function SessionsPanel() {
  const sessions = useMySessions();
  const revoke = useRevokeMySession();
  const revokeOthers = useRevokeOtherSessions();
  const prefs = usePreferences().data;
  const others = sessions.data?.filter((s) => !s.current).length ?? 0;
  const onError = (e: unknown) =>
    toast.error(apiErrorMessage(e, "Could not sign out the session."));

  return (
    <Card>
      {/* Below sm the action drops under the description instead of squeezing it. */}
      <CardHeader className="max-sm:grid-cols-1!">
        <CardTitle>Active sessions</CardTitle>
        <CardDescription>
          Browsers and devices signed in to your account. Signing out a session takes effect on its
          next request.
        </CardDescription>
        <CardAction className="max-sm:col-start-1 max-sm:row-span-1 max-sm:row-start-3 max-sm:justify-self-start">
          <Button
            variant="outline"
            disabled={others === 0 || revokeOthers.isPending}
            onClick={() =>
              revokeOthers.mutate(undefined, {
                onSuccess: (r) =>
                  toast.success(`Signed out ${r.revoked} session${r.revoked === 1 ? "" : "s"}`),
                onError,
              })
            }
          >
            <LogOutIcon /> Sign out all others
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent>
        {sessions.isPending ? (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-16" />
            <Skeleton className="h-16" />
          </div>
        ) : sessions.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(sessions.error, "Could not load sessions.")}
          </p>
        ) : (
          <ul className="flex flex-col divide-y rounded-lg border">
            {sessions.data.map((s) => (
              <SessionRow
                key={s.id}
                session={s}
                title={`Signed in ${formatDateTime(s.created_at, prefs)} · last active ${formatDateTime(s.last_seen_at, prefs)}`}
                pending={revoke.isPending && revoke.variables === s.id}
                onRevoke={() =>
                  revoke.mutate(s.id, {
                    onSuccess: () => toast.success("Session signed out"),
                    onError,
                  })
                }
              />
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}

function SessionRow({
  session: s,
  title,
  pending,
  onRevoke,
}: {
  session: Session;
  title: string;
  pending: boolean;
  onRevoke: () => void;
}) {
  const Icon = MOBILE_OS.test(s.os) ? SmartphoneIcon : MonitorIcon;
  return (
    <li className="flex items-center gap-3 px-3 py-3">
      <Icon className="size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="flex flex-wrap items-center gap-2 font-medium text-sm">
          {s.browser || "Unknown browser"} on {s.os || "unknown OS"}
          {s.current && <Badge variant="secondary">This session</Badge>}
        </span>
        <span className="truncate text-muted-foreground text-xs">
          {s.ip || "Unknown IP"} · {s.location || "Unknown location"}
        </span>
        <span className="text-muted-foreground text-xs" title={title}>
          Signed in with {authMethodLabel(s.method)} {formatRelative(s.created_at)} · last active{" "}
          {s.current ? "now" : formatRelative(s.last_seen_at)}
        </span>
      </div>
      {!s.current && (
        <Button variant="outline" size="sm" disabled={pending} onClick={onRevoke}>
          Sign out
        </Button>
      )}
    </li>
  );
}
