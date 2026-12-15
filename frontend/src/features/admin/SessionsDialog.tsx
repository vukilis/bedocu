import { LogOutIcon } from "lucide-react";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { useAdminUserSessions, useRevokeUserSession, useRevokeUserSessions } from "@/lib/api/admin";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import type { AdminUser } from "@/lib/api/types";
import { authMethodLabel } from "@/lib/auth-methods";
import { formatDateTime } from "@/lib/datetime";

/** Live sessions of one user, with revoke / revoke all. */
export function SessionsDialog({
  user,
  open,
  onOpenChange,
}: {
  user: AdminUser;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const sessions = useAdminUserSessions(user.id, { enabled: open });
  const prefs = usePreferences().data;
  const revoke = useRevokeUserSession();
  const revokeAll = useRevokeUserSessions();
  const onError = (e: unknown) => toast.error(apiErrorMessage(e, "Could not revoke the session."));
  const others = sessions.data?.filter((s) => !s.current).length ?? 0;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Sessions of {user.username}</DialogTitle>
          <DialogDescription>
            Revoking a session signs that browser out on its next request.
          </DialogDescription>
        </DialogHeader>
        {sessions.isPending ? (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-14" />
            <Skeleton className="h-14" />
          </div>
        ) : sessions.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(sessions.error, "Could not load sessions.")}
          </p>
        ) : sessions.data.length === 0 ? (
          <p className="py-6 text-center text-muted-foreground text-sm">No active sessions.</p>
        ) : (
          <ul className="flex max-h-[50vh] flex-col divide-y overflow-y-auto rounded-lg border">
            {sessions.data.map((s) => (
              <li key={s.id} className="flex items-center gap-3 px-3 py-2">
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className="flex items-center gap-2 font-medium text-sm">
                    {s.browser || "Unknown browser"} on {s.os || "unknown OS"}
                    {s.current && <Badge variant="secondary">This session</Badge>}
                  </span>
                  <span className="truncate text-muted-foreground text-xs">
                    {s.ip || "unknown IP"} · {s.location || "Unknown location"}
                  </span>
                  <span className="text-muted-foreground text-xs">
                    Signed in with {authMethodLabel(s.method)} {formatDateTime(s.created_at, prefs)}{" "}
                    · last active {formatDateTime(s.last_seen_at, prefs)}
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
                        { onSuccess: () => toast.success("Session revoked"), onError },
                      )
                    }
                  >
                    Revoke
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
        <DialogFooter>
          <Button
            variant="destructive"
            disabled={others === 0 || revokeAll.isPending}
            onClick={() =>
              revokeAll.mutate(user.id, {
                onSuccess: (r) =>
                  toast.success(`Revoked ${r.revoked} session${r.revoked === 1 ? "" : "s"}`),
                onError,
              })
            }
          >
            <LogOutIcon /> Revoke all
            {others > 0 && sessions.data?.some((s) => s.current) ? " others" : ""}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
