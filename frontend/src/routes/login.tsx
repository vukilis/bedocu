import { useQuery } from "@tanstack/react-query";
import { createFileRoute, Link, redirect, useNavigate } from "@tanstack/react-router";
import ArrowRightIcon from "lucide-react/icons/arrow-right";
import EyeIcon from "lucide-react/icons/eye";
import EyeOffIcon from "lucide-react/icons/eye-off";
import KeyRoundIcon from "lucide-react/icons/key-round";
import Loader2Icon from "lucide-react/icons/loader-circle";
import LockKeyholeIcon from "lucide-react/icons/lock-keyhole";
import QrCodeIcon from "lucide-react/icons/qr-code";
import ShieldAlertIcon from "lucide-react/icons/shield-alert";
import UserRoundIcon from "lucide-react/icons/user-round";
import { type FormEvent, useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { EmailSignIn } from "@/features/auth/EmailSignIn";
import { FormAlert, LoginLayout } from "@/features/auth/login-layout";
import { ProviderIcon } from "@/features/auth/provider-icons";
import { QrSignIn } from "@/features/auth/QrSignIn";
import { externalSignInMessage, signInErrorMessage } from "@/features/auth/sign-in-errors";
import { MFA_EXPIRED_MESSAGE, TotpStep } from "@/features/auth/TotpStep";
import {
  type ExternalSignIn,
  ssoProvider,
  useExternalSignIn,
} from "@/features/auth/use-external-sign-in";
import { usePasskeySignIn } from "@/features/auth/use-passkey-sign-in";
import { useDocumentTitle } from "@/features/branding/branding";
import {
  authMethodsQueryOptions,
  isTotpRequired,
  lastAuthProvider,
  meQueryOptions,
  safeRedirect,
  ssoProviderId,
  stashReturnTo,
  useLogin,
} from "@/lib/api/auth";
import { useBranding } from "@/lib/api/branding";
import type { AuthMethod, AuthMethodId } from "@/lib/api/types";
import { isPasskeySupported } from "@/lib/webauthn";

interface LoginSearch {
  redirect?: string;
  /** A failed SSO sign-in (full-page flow, from /login/done). */
  error?: string;
}

export const Route = createFileRoute("/login")({
  validateSearch: (search: Record<string, unknown>): LoginSearch => ({
    ...(typeof search.redirect === "string" ? { redirect: search.redirect } : {}),
    ...(typeof search.error === "string" && search.error ? { error: search.error } : {}),
  }),
  beforeLoad: async ({ context, search }) => {
    // Already logged in: skip the form.
    const user = await context.queryClient.ensureQueryData(meQueryOptions);
    if (user) throw redirect({ href: safeRedirect(search.redirect), replace: true });
  },
  // Which sign-in methods to show; an unreachable server falls back to the
  // password form (its submit then reports the network error).
  loader: ({ context }) =>
    context.queryClient.ensureQueryData(authMethodsQueryOptions).catch(() => undefined),
  component: LoginPage,
});

/**
 * Shown when BEDOCU_AUTH_METHODS leaves no usable sign-in method, or (admin)
 * when none of the configured methods works for any administrator.
 */
function NoMethodsNotice({ admin = false }: { admin?: boolean }) {
  return (
    <div
      role="alert"
      className="flex items-start gap-3 rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-sm"
    >
      <ShieldAlertIcon aria-hidden="true" className="mt-0.5 size-5 shrink-0 text-amber-600" />
      <div className="flex flex-col gap-1">
        <p className="font-medium">
          {admin
            ? "No administrator can sign in with the configured methods"
            : "No sign-in method is configured"}
        </p>
        <p className="text-muted-foreground">
          {admin ? "Add a method to " : "An administrator has to enable one with "}
          <code>BEDOCU_AUTH_METHODS</code> in <code>.env</code> and restart bedocu
          {admin ? ", or run " : "."}
          {admin && (
            <>
              <code>bedocu reset-admin</code>.
            </>
          )}
        </p>
      </div>
    </div>
  );
}

function LoginPage() {
  const search = Route.useSearch();
  const navigate = useNavigate();
  const version = useBranding().data?.version;
  // undefined (server unreachable) → the password form.
  const methodsData = useQuery(authMethodsQueryOptions).data;
  const methods = methodsData?.methods;
  const has = (id: AuthMethodId) => methods?.some((m) => m.id === id) ?? false;
  const hasPassword = !methods || has("password");
  const emailCode = has("email_code");
  const magicLink = has("magic_link");
  // SSO providers (sso:<id>, GUI or .env), after the built-in methods.
  const sso = methods?.filter((m) => ssoProviderId(m.id) !== null) ?? [];
  const passkey = has("passkey");
  const qr = has("qr");
  const passkeySupported = passkey && isPasskeySupported();
  const none = !hasPassword && !emailCode && !magicLink && !passkey && !qr && sso.length === 0;
  // The two-factor step after password or email code (totp_required), and the QR code view.
  const [step, setStep] = useState<"methods" | "totp" | "qr">("methods");
  // Why the two-factor step sent the user back (its challenge expired).
  const [restartMessage, setRestartMessage] = useState<string | null>(null);
  useDocumentTitle("Sign in");

  const target = safeRedirect(search.redirect);
  // For the ways that come back in another tab or page (magic link, SSO).
  useEffect(() => stashReturnTo(target), [target]);
  const onSignedIn = () => navigate({ href: target, replace: true });
  const external = useExternalSignIn(onSignedIn);
  // Passkey autofill needs the username field of the password form.
  const passkeyLogin = usePasskeySignIn(onSignedIn, passkeySupported && hasPassword);
  // The error of a full-page external sign-in, until the next popup attempt.
  const externalError =
    external.error ??
    (search.error ? externalSignInMessage(search.error, lastAuthProvider()) : null);
  const email = emailCode || magicLink;
  const onTotpRequired = () => {
    setRestartMessage(null);
    setStep("totp");
  };

  if (step === "totp") {
    return (
      <LoginLayout
        version={version}
        title="Two-factor authentication"
        subtitle="One more step to sign in."
      >
        <TotpStep
          onSignedIn={onSignedIn}
          onExpired={() => {
            setRestartMessage(MFA_EXPIRED_MESSAGE);
            setStep("methods");
          }}
          onCancel={() => setStep("methods")}
        />
      </LoginLayout>
    );
  }

  if (step === "qr") {
    return (
      <LoginLayout
        version={version}
        title="Sign in with a QR code"
        subtitle="Approve this sign-in from a device you already use."
      >
        <QrSignIn onSignedIn={onSignedIn} onCancel={() => setStep("methods")} />
      </LoginLayout>
    );
  }

  if (external.waiting !== null) {
    return (
      <LoginLayout version={version}>
        <ExternalWaiting label={external.waiting} onCancel={external.cancel} />
      </LoginLayout>
    );
  }

  return (
    <LoginLayout version={version}>
      {none ? (
        <NoMethodsNotice />
      ) : (
        <div className="flex flex-col gap-6">
          {methodsData?.admin_locked_out && <NoMethodsNotice admin />}
          {restartMessage && <FormAlert>{restartMessage}</FormAlert>}
          {externalError && <FormAlert>{externalError}</FormAlert>}
          {hasPassword && (
            <PasswordForm
              onSignedIn={onSignedIn}
              onTotpRequired={onTotpRequired}
              webauthn={passkeySupported}
            />
          )}
          {hasPassword && methodsData?.signup && (
            <p className="text-center text-muted-foreground text-sm">
              Don't have an account?{" "}
              <Link
                to="/signup"
                search={search.redirect ? { redirect: search.redirect } : {}}
                className="font-medium text-primary underline-offset-4 hover:underline"
              >
                Create one
              </Link>
            </p>
          )}
          {hasPassword && (email || passkey || qr || sso.length > 0) && <OrDivider />}
          {passkey && (
            <PasskeyButton
              supported={passkeySupported}
              pending={passkeyLogin.pending}
              error={passkeyLogin.error}
              onClick={passkeyLogin.start}
            />
          )}
          {qr && (
            <Button
              type="button"
              variant="outline"
              size="lg"
              className="h-11 w-full"
              onClick={() => {
                setRestartMessage(null);
                setStep("qr");
              }}
            >
              <QrCodeIcon aria-hidden="true" className="size-4" />
              Sign in with QR code
            </Button>
          )}
          {sso.map((m) => (
            <SSOButton
              key={m.id}
              method={m}
              onClick={() => external.start(ssoProvider(ssoProviderId(m.id) ?? 0, m.label, target))}
            />
          ))}
          {email && (
            <EmailSignIn
              code={emailCode}
              link={magicLink}
              primary={!hasPassword}
              onSignedIn={onSignedIn}
              onTotpRequired={onTotpRequired}
            />
          )}
        </div>
      )}
    </LoginLayout>
  );
}

/** "Sign in with a passkey", with its error; disabled where WebAuthn is missing. */
function PasskeyButton({
  supported,
  pending,
  error,
  onClick,
}: {
  supported: boolean;
  pending: boolean;
  error: unknown;
  onClick: () => void;
}) {
  return (
    <div className="flex flex-col gap-2">
      <Button
        type="button"
        variant="outline"
        size="lg"
        className="h-11 w-full"
        disabled={!supported || pending}
        onClick={onClick}
      >
        {pending ? (
          <Loader2Icon aria-hidden="true" className="size-4 animate-spin" />
        ) : (
          <KeyRoundIcon aria-hidden="true" className="size-4" />
        )}
        Sign in with a passkey
      </Button>
      {!supported && (
        <p className="text-center text-muted-foreground text-xs">
          This browser doesn't support passkeys.
        </p>
      )}
      {error ? <FormAlert>{signInErrorMessage(error, "passkey")}</FormAlert> : null}
    </div>
  );
}

/** An SSO provider's button: "Continue with <name>". */
function SSOButton({ method, onClick }: { method: AuthMethod; onClick: () => void }) {
  return (
    <Button type="button" variant="outline" size="lg" className="h-11 w-full" onClick={onClick}>
      <ProviderIcon template={method.template} />
      Continue with {method.label}
    </Button>
  );
}

/** While the sign-in popup is open: it reports back over BroadcastChannel. */
function ExternalWaiting({
  label,
  onCancel,
}: {
  label: string;
  onCancel: ExternalSignIn["cancel"];
}) {
  return (
    <div className="flex flex-col gap-4">
      <p className="flex items-center gap-2 text-muted-foreground text-sm" aria-live="polite">
        <Loader2Icon aria-hidden="true" className="size-4 animate-spin" />
        Continue in the {label} window…
      </p>
      <Button type="button" variant="ghost" className="w-full" onClick={onCancel}>
        Cancel
      </Button>
    </div>
  );
}

function OrDivider() {
  return (
    <div className="flex items-center gap-3 text-muted-foreground text-xs uppercase tracking-wider">
      <span aria-hidden="true" className="h-px flex-1 bg-border" />
      or
      <span aria-hidden="true" className="h-px flex-1 bg-border" />
    </div>
  );
}

function PasswordForm({
  onSignedIn,
  onTotpRequired,
  webauthn = false,
}: {
  onSignedIn: () => void;
  /** The account has two-factor on: ask for a code next. */
  onTotpRequired: () => void;
  /** Offer passkeys in the username field's autofill (conditional UI). */
  webauthn?: boolean;
}) {
  const login = useLogin();
  const [showPassword, setShowPassword] = useState(false);

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    login.mutate(
      {
        username: String(form.get("username") ?? ""),
        password: String(form.get("password") ?? ""),
      },
      { onSuccess: (res) => (isTotpRequired(res) ? onTotpRequired() : onSignedIn()) },
    );
  }

  return (
    <form className="flex flex-col gap-5" onSubmit={onSubmit}>
      <div className="flex flex-col gap-2">
        <Label htmlFor="username">Username</Label>
        <div className="relative">
          <UserRoundIcon
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            id="username"
            name="username"
            autoComplete={webauthn ? "username webauthn" : "username"}
            autoCapitalize="none"
            spellCheck={false}
            required
            autoFocus
            className="h-11 pl-9"
          />
        </div>
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor="password">Password</Label>
        <div className="relative">
          <LockKeyholeIcon
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            id="password"
            name="password"
            type={showPassword ? "text" : "password"}
            autoComplete="current-password"
            required
            className="h-11 pr-10 pl-9"
          />
          <button
            type="button"
            onClick={() => setShowPassword((v) => !v)}
            aria-label={showPassword ? "Hide password" : "Show password"}
            aria-pressed={showPassword}
            className="absolute top-1/2 right-1.5 flex size-8 -translate-y-1/2 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            {showPassword ? <EyeOffIcon className="size-4" /> : <EyeIcon className="size-4" />}
          </button>
        </div>
      </div>
      {login.isError && <FormAlert>{signInErrorMessage(login.error, "password")}</FormAlert>}
      <Button type="submit" size="lg" className="group mt-1 h-11 w-full" disabled={login.isPending}>
        {login.isPending ? (
          <>
            <Loader2Icon className="size-4 animate-spin" />
            Signing in…
          </>
        ) : (
          <>
            Sign in
            <ArrowRightIcon className="size-4 transition-transform group-hover:translate-x-0.5" />
          </>
        )}
      </Button>
    </form>
  );
}
