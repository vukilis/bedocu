import { MailIcon, RefreshCwIcon } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardAction, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { useAdminAuth } from "@/lib/api/admin";
import { apiErrorMessage } from "@/lib/api/errors";
import type {
  AdminAuthMail,
  AdminAuthMethod,
  AdminAuthMethodStatus,
  AdminAuthSetting,
} from "@/lib/api/types";
import { SSOProvidersCard } from "./SSOProvidersCard";

const METHOD_STATUS: Record<AdminAuthMethodStatus, { label: string; cls: string }> = {
  ok: {
    label: "Available",
    cls: "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400",
  },
  off: { label: "Off", cls: "border-border bg-muted text-muted-foreground" },
  not_implemented: {
    label: "Not implemented yet",
    cls: "border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-400",
  },
  error: {
    label: "Error",
    cls: "border-destructive/30 bg-destructive/10 text-destructive",
  },
};

const MAIL_STATUS: Record<AdminAuthMail["status"], { label: string; cls: string }> = {
  ok: { label: "Working", cls: METHOD_STATUS.ok.cls },
  off: METHOD_STATUS.off,
  error: METHOD_STATUS.error,
};

const MAIL_MODE: Record<AdminAuthMail["mode"], string> = {
  off: "Off (no SMTP configured)",
  smtp: "SMTP",
  dev: "Dev mode (mails are logged, not sent)",
};

function minutes(seconds: number): string {
  const m = Math.round(seconds / 60);
  return m === 1 ? "1 minute" : `${m} minutes`;
}

/**
 * Admin → Authentication (v5.0.0): read-only view of the sign-in methods and
 * mail. Everything comes from BEDOCU_* env vars (decided 2026-12-13).
 */
export function AuthenticationPanel() {
  const auth = useAdminAuth();

  return (
    <section className="flex flex-col gap-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="font-semibold">Authentication</h2>
          <p className="text-muted-foreground text-sm">
            Sign-in methods and mail are configured with <code>BEDOCU_*</code> environment
            variables. To change them, edit <code>.env</code> and restart bedocu.
          </p>
        </div>
        <Button
          variant="outline"
          size="sm"
          onClick={() => auth.refetch()}
          disabled={auth.isFetching}
        >
          <RefreshCwIcon className={auth.isFetching ? "animate-spin" : undefined} aria-hidden />
          {auth.isFetching ? "Checking…" : "Check again"}
        </Button>
      </div>

      {auth.isPending ? (
        <div className="flex flex-col gap-3" aria-busy="true">
          <p className="text-muted-foreground text-sm">Checking sign-in methods and mail…</p>
          <Skeleton className="h-24 rounded-xl" />
          <Skeleton className="h-24 rounded-xl" />
          <Skeleton className="h-24 rounded-xl" />
        </div>
      ) : auth.isError ? (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(auth.error, "Could not load the authentication settings.")}
        </p>
      ) : (
        <>
          <div className="flex flex-col gap-2">
            <h3 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">
              Sign-in methods
            </h3>
            <div className="flex flex-col gap-3">
              {auth.data.methods.map((m) => (
                <MethodCard key={m.id} method={m} />
              ))}
            </div>
          </div>

          <SSOProvidersCard />

          <div className="grid gap-3 md:grid-cols-2">
            <MailCard mail={auth.data.mail} />
            <Card className="gap-3 py-4">
              <CardHeader className="px-4">
                <CardTitle>General</CardTitle>
              </CardHeader>
              <CardContent className="px-4">
                <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
                  <dt className="text-muted-foreground">Self sign-up</dt>
                  <dd>{auth.data.signup ? "On" : "Off"}</dd>
                  <dt className="text-muted-foreground">Allowed domains</dt>
                  <dd className="break-words">
                    {auth.data.allowed_domains.length > 0
                      ? auth.data.allowed_domains.join(", ")
                      : "Any"}
                  </dd>
                  <dt className="text-muted-foreground">Two-factor (TOTP)</dt>
                  <dd>
                    {auth.data.totp_available ? (
                      "Available"
                    ) : (
                      <span className="text-amber-700 dark:text-amber-400">
                        Needs <code>BEDOCU_SECRET_KEY</code>
                      </span>
                    )}
                  </dd>
                  <dt className="text-muted-foreground">Email code valid for</dt>
                  <dd>{minutes(auth.data.code_ttl_seconds)}</dd>
                  <dt className="text-muted-foreground">Magic link valid for</dt>
                  <dd>{minutes(auth.data.link_ttl_seconds)}</dd>
                </dl>
                <p className="mt-2 text-muted-foreground text-xs">
                  Self sign-up is set with <code>BEDOCU_AUTH_SIGNUP</code>: off means only admins
                  create users. Allowed domains limit new accounts. Every user may turn on
                  two-factor in Settings → Security while <code>BEDOCU_SECRET_KEY</code> is set.
                </p>
              </CardContent>
            </Card>
          </div>
        </>
      )}
    </section>
  );
}

function StatusBadge({ status }: { status: { label: string; cls: string } }) {
  return (
    <Badge variant="outline" className={status.cls}>
      {status.label}
    </Badge>
  );
}

function MethodCard({ method }: { method: AdminAuthMethod }) {
  return (
    <Card className="gap-3 py-4">
      <CardHeader className="px-4">
        <CardTitle className="flex items-center gap-2">
          {method.label}
          <code className="font-normal text-muted-foreground text-xs">{method.id}</code>
        </CardTitle>
        <CardAction>
          <StatusBadge status={METHOD_STATUS[method.status]} />
        </CardAction>
      </CardHeader>
      {(method.error || method.settings.length > 0) && (
        <CardContent className="flex flex-col gap-3 px-4">
          {method.error && (
            <p className="text-destructive text-sm" role="alert">
              {method.error}
            </p>
          )}
          <SettingsList settings={method.settings} />
        </CardContent>
      )}
    </Card>
  );
}

function MailCard({ mail }: { mail: AdminAuthMail }) {
  return (
    <Card className="gap-3 py-4">
      <CardHeader className="px-4">
        <CardTitle className="flex items-center gap-2">
          <MailIcon className="size-4 text-muted-foreground" aria-hidden />
          Mail
        </CardTitle>
        <CardAction>
          <StatusBadge status={MAIL_STATUS[mail.status]} />
        </CardAction>
      </CardHeader>
      <CardContent className="flex flex-col gap-3 px-4">
        <p className="text-sm">
          <span className="text-muted-foreground">Mode: </span>
          {MAIL_MODE[mail.mode] ?? mail.mode}
        </p>
        {mail.error && (
          <p className="text-destructive text-sm" role="alert">
            {mail.error}
          </p>
        )}
        <p className="text-muted-foreground text-xs">
          Email code and magic link sign-in need working mail.
        </p>
        <SettingsList settings={mail.settings} />
      </CardContent>
    </Card>
  );
}

function SettingsList({ settings }: { settings: AdminAuthSetting[] }) {
  if (settings.length === 0) return null;
  return (
    <dl className="grid grid-cols-1 gap-x-4 gap-y-1 text-sm sm:grid-cols-[minmax(0,auto)_1fr]">
      {settings.map((s) => (
        <div key={s.env} className="contents">
          <dt className="min-w-0 break-all">
            <code className="text-xs">{s.env}</code>
          </dt>
          <dd className="mb-1 min-w-0 break-all sm:mb-0">
            <SettingValue setting={s} />
          </dd>
        </div>
      ))}
    </dl>
  );
}

function SettingValue({ setting }: { setting: AdminAuthSetting }) {
  if (setting.secret) {
    return setting.value ? (
      <span>set</span>
    ) : (
      <span className="text-muted-foreground italic">not set</span>
    );
  }
  return setting.value ? (
    <span>{setting.value}</span>
  ) : (
    <span className="text-muted-foreground italic">not set</span>
  );
}
