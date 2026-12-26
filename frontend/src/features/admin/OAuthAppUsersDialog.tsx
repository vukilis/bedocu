import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { scopeText } from "@/features/settings/api-keys";
import { apiErrorMessage } from "@/lib/api/errors";
import { useAdminRevokeOAuthGrant, useOAuthAppUsers } from "@/lib/api/oauth-apps";
import { usePreferences } from "@/lib/api/preferences";
import type { OAuthAppListItem } from "@/lib/api/types";
import { formatDateTime, formatRelative } from "@/lib/datetime";

/** Who allowed an app, with Revoke. */
export function OAuthAppUsersDialog({
  app,
  onClose,
}: {
  app: OAuthAppListItem;
  onClose: () => void;
}) {
  const prefs = usePreferences().data;
  const users = useOAuthAppUsers(app.id);
  const revoke = useAdminRevokeOAuthGrant();
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Users of “{app.name}”</DialogTitle>
          <DialogDescription>
            They allowed the application to use bedocu as them. After Revoke it has to ask again.
          </DialogDescription>
        </DialogHeader>
        {users.isPending ? (
          <Skeleton className="h-14" />
        ) : users.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(users.error, "Could not load the users.")}
          </p>
        ) : users.data.length === 0 ? (
          <p className="text-muted-foreground text-sm">Nobody uses it yet.</p>
        ) : (
          <ul className="flex flex-col divide-y rounded-lg border">
            {users.data.map((g) => (
              <li key={g.id} className="flex items-center gap-3 px-3 py-2">
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className="break-words text-sm">
                    {g.display_name || g.user.username}{" "}
                    <span className="text-muted-foreground">@{g.user.username}</span>
                  </span>
                  <span className="text-muted-foreground text-xs">
                    {g.scopes.map(scopeText).join(", ")}
                  </span>
                  <span className="text-muted-foreground text-xs">
                    Allowed {formatDateTime(g.created_at, prefs)} ·{" "}
                    {g.last_used_at ? `last used ${formatRelative(g.last_used_at)}` : "never used"}
                  </span>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={revoke.isPending}
                  aria-label={`Revoke access to ${g.user.username}`}
                  onClick={() =>
                    revoke.mutate(
                      { appId: app.id, grantId: g.id, userId: g.user.id },
                      {
                        onSuccess: () => toast.success("Access revoked"),
                        onError: (e) =>
                          toast.error(apiErrorMessage(e, "Could not revoke the access.")),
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
      </DialogContent>
    </Dialog>
  );
}
