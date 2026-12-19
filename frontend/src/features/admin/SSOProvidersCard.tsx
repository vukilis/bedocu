// Admin → Authentication → SSO providers (decided 2026-12-13, Memos-style):
// OAuth 2.0 providers added from the GUI, with an encrypted client secret, and
// (decided 2026-12-15) providers declared in .env (BEDOCU_SSO_PROVIDERS), which
// are read-only here: a "from .env" badge and their env var prefix instead of
// Edit; one removed from .env can only be deleted.
import {
  CheckIcon,
  FileCogIcon,
  KeyRoundIcon,
  MoreHorizontalIcon,
  PencilIcon,
  PlugZapIcon,
  PlusIcon,
  Trash2Icon,
  TriangleAlertIcon,
  XIcon,
} from "lucide-react";
import { lazy, Suspense, useState } from "react";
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
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { ProviderIcon } from "@/features/auth/provider-icons";
import { useAdminSSOProviders, useDeleteSSOProvider, useUpdateSSOProvider } from "@/lib/api/admin";
import { useTestSSOProvider } from "@/lib/api/admin-auth";
import { apiErrorMessage } from "@/lib/api/errors";
import type {
  AdminSSOProvider,
  AdminSSOProviderStatus,
  ProviderTestResult,
  SSOTemplateInfo,
} from "@/lib/api/types";
import { formatRelative } from "@/lib/datetime";
import { RedirectUrl } from "./redirect-url";
import { envVarPrefix, templateDef } from "./sso-templates";

const SSOProviderDialog = lazy(() => import("./SSOProviderDialog"));

const STATUS: Record<AdminSSOProviderStatus, { label: string; cls: string }> = {
  ok: {
    label: "Available",
    cls: "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400",
  },
  off: { label: "Off", cls: "border-border bg-muted text-muted-foreground" },
  error: { label: "Error", cls: "border-destructive/30 bg-destructive/10 text-destructive" },
};

const ENV_BADGE = "border-sky-500/30 bg-sky-500/10 text-sky-700 dark:text-sky-400";

/** Labels of the connection test's checks (Go: ssoproviders.Test). */
const CHECK_LABELS: Record<string, string> = {
  discovery: "OpenID discovery",
  authorization_endpoint: "Authorization endpoint",
  userinfo_endpoint: "Userinfo endpoint",
  client_credentials: "Client ID and secret",
};

/** The dialog's state: closed, adding, or editing one provider. */
type Editing = { provider: AdminSSOProvider | null } | null;

export function SSOProvidersCard() {
  const providers = useAdminSSOProviders();
  const [editing, setEditing] = useState<Editing>(null);
  const [deleting, setDeleting] = useState<AdminSSOProvider | null>(null);
  const remove = useDeleteSSOProvider();
  const keyConfigured = providers.data?.secret_key_configured ?? false;
  const templates = providers.data?.templates ?? [];

  return (
    <Card className="gap-3 py-4">
      <CardHeader className="px-4">
        <CardTitle className="flex items-center gap-2">
          <KeyRoundIcon className="size-4 text-muted-foreground" aria-hidden />
          SSO providers
        </CardTitle>
        <CardDescription>
          OAuth 2.0 providers (GitHub, GitLab, Google, OpenID Connect or any other) added here.
          Enabled ones show “Continue with …” on the login page and can be linked in Settings →
          Security. Providers can also be declared in <code>.env</code> (
          <code>BEDOCU_SSO_PROVIDERS</code>); those are read-only here.
        </CardDescription>
        <CardAction>
          <Button
            size="sm"
            onClick={() => setEditing({ provider: null })}
            disabled={!providers.data || !keyConfigured}
            title={keyConfigured ? undefined : "Set BEDOCU_SECRET_KEY first"}
          >
            <PlusIcon aria-hidden /> Add provider
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="flex flex-col gap-3 px-4">
        {providers.data && !keyConfigured && <SecretKeyNotice />}
        {providers.isPending ? (
          <Skeleton className="h-16 rounded-lg" />
        ) : providers.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(providers.error, "Could not load the SSO providers.")}
          </p>
        ) : providers.data.items.length === 0 ? (
          <p className="text-muted-foreground text-sm">No SSO providers yet.</p>
        ) : (
          <ul className="divide-y rounded-lg border">
            {providers.data.items.map((p) => (
              <ProviderRow
                key={p.id}
                provider={p}
                templates={templates}
                onEdit={() => setEditing({ provider: p })}
                onDelete={() => {
                  remove.reset();
                  setDeleting(p);
                }}
              />
            ))}
          </ul>
        )}
        {remove.isError && (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(remove.error, "Could not delete the provider.")}
          </p>
        )}
      </CardContent>

      {editing !== null && (
        <Suspense fallback={null}>
          <SSOProviderDialog
            open
            onOpenChange={(open) => !open && setEditing(null)}
            provider={editing.provider}
            secretKeyConfigured={keyConfigured}
            templates={templates}
          />
        </Suspense>
      )}

      <AlertDialog open={deleting !== null} onOpenChange={(open) => !open && setDeleting(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete {deleting?.name}?</AlertDialogTitle>
            <AlertDialogDescription>
              The provider disappears from the login page, and every account linked through it is
              unlinked. Users who signed in only with it need another sign-in method (a password, a
              verified email or another linked account). This can't be undone.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() => {
                if (!deleting) return;
                const name = deleting.name;
                remove.mutate(deleting.id, { onSuccess: () => toast.success(`${name} deleted`) });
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

function SecretKeyNotice() {
  return (
    <div
      role="alert"
      className="flex items-start gap-3 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2.5 text-sm"
    >
      <TriangleAlertIcon aria-hidden className="mt-0.5 size-4 shrink-0 text-amber-600" />
      <p>
        Client secrets are stored encrypted with <code>BEDOCU_SECRET_KEY</code>, which is not set.
        Add it to <code>.env</code> (at least 32 random characters, e.g.{" "}
        <code>openssl rand -base64 32</code>) and restart bedocu. Until then providers can't be
        added here and existing ones are not offered on the login page (providers declared in{" "}
        <code>.env</code> don't need it). Keep the key: changing it makes stored secrets unreadable.
      </p>
    </div>
  );
}

function ProviderRow({
  provider: p,
  templates,
  onEdit,
  onDelete,
}: {
  provider: AdminSSOProvider;
  templates: readonly SSOTemplateInfo[];
  onEdit: () => void;
  onDelete: () => void;
}) {
  const update = useUpdateSSOProvider();
  const test = useTestSSOProvider();
  const [result, setResult] = useState<ProviderTestResult | null>(null);
  const status = STATUS[p.status] ?? STATUS.error;
  const fromEnv = p.source === "env";
  // An env provider no longer in BEDOCU_SSO_PROVIDERS: disabled, delete only.
  const removedFromEnv = fromEnv && !p.managed;

  const toggle = (enabled: boolean) =>
    update.mutate(
      { id: p.id, enabled },
      {
        onSuccess: () => toast.success(`${p.name} ${enabled ? "enabled" : "disabled"}`),
        onError: (err) =>
          toast.error(
            apiErrorMessage(err, `Could not ${enabled ? "enable" : "disable"} ${p.name}.`),
          ),
      },
    );

  return (
    <li className="flex flex-col gap-2 p-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <ProviderIcon template={p.template} className="size-5 shrink-0" />
        <div className="flex min-w-0 flex-1 flex-col">
          <span className="truncate font-medium text-sm">{p.name}</span>
          <span className="text-muted-foreground text-xs">
            {templateDef(templates, p.template).label}
            {p.client_id ? ` · ${p.client_id}` : ""}
          </span>
          <span className="text-muted-foreground text-xs">
            {p.identities_count === 1
              ? "1 linked account"
              : `${p.identities_count} linked accounts`}
            {p.last_used_at !== null && ` · last sign-in ${formatRelative(p.last_used_at)}`}
          </span>
        </div>
        {fromEnv && (
          <Badge
            variant="outline"
            className={ENV_BADGE}
            title={`Declared in .env (BEDOCU_SSO_PROVIDERS key "${p.env_key}")`}
          >
            <FileCogIcon aria-hidden /> from .env
          </Badge>
        )}
        <Badge variant="outline" className={status.cls}>
          {status.label}
        </Badge>
        {!removedFromEnv && (
          <Button
            variant="outline"
            size="sm"
            disabled={test.isPending}
            title="Check the endpoints and the client ID and secret (stores nothing)"
            onClick={() =>
              test.mutate(p.id, {
                onSuccess: setResult,
                onError: (err) => toast.error(apiErrorMessage(err, `Could not test ${p.name}.`)),
              })
            }
          >
            <PlugZapIcon aria-hidden /> {test.isPending ? "Testing…" : "Test"}
          </Button>
        )}
        {!removedFromEnv && (
          <Switch
            checked={p.enabled}
            disabled={update.isPending}
            onCheckedChange={toggle}
            aria-label={`${p.enabled ? "Disable" : "Enable"} ${p.name}`}
            title={p.enabled ? "Enabled" : "Disabled"}
          />
        )}
        {(!fromEnv || removedFromEnv) && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" size="icon-sm" aria-label={`Actions for ${p.name}`}>
                <MoreHorizontalIcon />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-40">
              {!fromEnv && (
                <>
                  <DropdownMenuItem onSelect={onEdit}>
                    <PencilIcon /> Edit
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                </>
              )}
              <DropdownMenuItem variant="destructive" onSelect={onDelete}>
                <Trash2Icon /> Delete
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </div>
      {removedFromEnv ? (
        <p className="text-muted-foreground text-sm">
          Removed from <code>BEDOCU_SSO_PROVIDERS</code>, so it is disabled. Add{" "}
          <code>{p.env_key}</code> back to <code>.env</code> and restart to use it again, or delete
          it (its linked accounts are unlinked).
        </p>
      ) : (
        p.error && (
          <p className="text-destructive text-sm" role="alert">
            {p.error}
          </p>
        )
      )}
      {result && <TestResult result={result} onClose={() => setResult(null)} />}
      {fromEnv && !removedFromEnv && (
        <p className="text-muted-foreground text-xs">
          Configured in <code>.env</code> with <code>{envVarPrefix(p.env_key)}*</code>; change it
          there and restart bedocu. The switch stays as you set it across restarts.
        </p>
      )}
      {p.field_groups && (
        <p className="text-muted-foreground text-xs">
          Groups synced from <code>{p.field_groups}</code>
          {p.admin_group ? (
            <>
              ; members of <code>{p.admin_group}</code> get the admin role
            </>
          ) : null}
          .
        </p>
      )}
      <RedirectUrl url={p.redirect_url} />
    </li>
  );
}

function TestResult({ result, onClose }: { result: ProviderTestResult; onClose: () => void }) {
  return (
    <div
      role="status"
      className={`flex flex-col gap-1.5 rounded-md border px-3 py-2 text-sm ${
        result.ok
          ? "border-emerald-500/30 bg-emerald-500/5"
          : "border-destructive/30 bg-destructive/5"
      }`}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="font-medium">
          {result.ok ? "Connection test passed" : "Connection test found problems"}
        </span>
        <Button variant="ghost" size="icon-sm" aria-label="Close the test result" onClick={onClose}>
          <XIcon />
        </Button>
      </div>
      <ul className="flex flex-col gap-1">
        {result.checks.map((c) => (
          <li key={c.name} className="flex items-start gap-2">
            {c.ok ? (
              <CheckIcon aria-label="passed" className="mt-0.5 size-4 shrink-0 text-emerald-600" />
            ) : (
              <XIcon aria-label="failed" className="mt-0.5 size-4 shrink-0 text-destructive" />
            )}
            <span className="min-w-0 break-words">
              <span className="font-medium">{CHECK_LABELS[c.name] ?? c.name}</span>
              {c.detail && <span className="text-muted-foreground">: {c.detail}</span>}
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}
