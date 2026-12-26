import { useState } from "react";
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
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { AppLogo } from "@/features/oauth/AppLogo";
import { apiErrorMessage } from "@/lib/api/errors";
import { useMyOAuthGrants, useRevokeOAuthGrant } from "@/lib/api/oauth-apps";
import { usePreferences } from "@/lib/api/preferences";
import type { OAuthGrant } from "@/lib/api/types";
import { formatDateTime, formatRelative } from "@/lib/datetime";
import { scopeText } from "./api-keys";

/** Settings → Developer → Authorized apps: OAuth grants of the user. */
export function AuthorizedAppsPanel() {
  const grants = useMyOAuthGrants();
  const revoke = useRevokeOAuthGrant();
  const [revoking, setRevoking] = useState<OAuthGrant | null>(null);

  return (
    <Card>
      <CardHeader>
        <CardTitle>Authorized apps</CardTitle>
        <CardDescription>
          Applications you allowed to use bedocu as you. Each one can do only what is listed, and
          only as long as it is here.
        </CardDescription>
      </CardHeader>
      <CardContent>
        {grants.isPending ? (
          <Skeleton className="h-20" />
        ) : grants.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(grants.error, "Could not load the authorized apps.")}
          </p>
        ) : grants.data.length === 0 ? (
          <p className="text-muted-foreground text-sm">You haven't allowed any application yet.</p>
        ) : (
          <ul className="flex flex-col divide-y rounded-lg border">
            {grants.data.map((g) => (
              <GrantRow key={g.id} grant={g} onRevoke={() => setRevoking(g)} />
            ))}
          </ul>
        )}
      </CardContent>

      <AlertDialog open={revoking !== null} onOpenChange={(open) => !open && setRevoking(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Revoke access of “{revoking?.app.name}”?</AlertDialogTitle>
            <AlertDialogDescription>
              It stops working with your account at once. What it already read or changed stays as
              it is. You can allow it again from the application.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (!revoking) return;
                revoke.mutate(revoking.id, {
                  onSuccess: () => toast.success("Access revoked"),
                  onError: (e) => toast.error(apiErrorMessage(e, "Could not revoke the access.")),
                });
              }}
            >
              Revoke access
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  );
}

function GrantRow({ grant: g, onRevoke }: { grant: OAuthGrant; onRevoke: () => void }) {
  const prefs = usePreferences().data;
  return (
    <li className="flex items-start gap-3 px-3 py-3">
      <AppLogo url={g.app.logo_url} className="size-9" />
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="flex flex-wrap items-center gap-2 font-medium text-sm">
          <span className="break-words">{g.app.name}</span>
          {!g.app_enabled && (
            <Badge variant="outline" title="An administrator has turned this application off">
              Turned off
            </Badge>
          )}
        </span>
        <span className="flex flex-wrap gap-1">
          {g.scopes.map((s) => (
            <Badge key={s} variant="secondary" title={s}>
              {scopeText(s)}
            </Badge>
          ))}
        </span>
        <span className="text-muted-foreground text-xs">
          Allowed {formatDateTime(g.created_at, prefs)} ·{" "}
          {g.last_used_at ? `last used ${formatRelative(g.last_used_at)}` : "never used"}
        </span>
      </div>
      <Button
        variant="outline"
        size="sm"
        onClick={onRevoke}
        aria-label={`Revoke access of ${g.app.name}`}
      >
        Revoke
      </Button>
    </li>
  );
}
