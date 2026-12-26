import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import ArrowLeftIcon from "lucide-react/icons/arrow-left";
import Loader2Icon from "lucide-react/icons/loader-circle";
import ShieldAlertIcon from "lucide-react/icons/shield-alert";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { FormAlert, LoginLayout } from "@/features/auth/login-layout";
import { signInErrorMessage } from "@/features/auth/sign-in-errors";
import { MFA_EXPIRED_MESSAGE, TotpStep } from "@/features/auth/TotpStep";
import { useDocumentTitle } from "@/features/branding/branding";
import { isTotpRequired, magicLinkToken, takeReturnTo, useVerifyMagicLink } from "@/lib/api/auth";
import { useBranding } from "@/lib/api/branding";

// The mailed sign-in link: /login/magic#<token>. The token sits in the
// fragment, so it never reaches a server log or a Referer header; the page
// drops it from the address bar before it posts it.
export const Route = createFileRoute("/login_/magic")({
  component: MagicLinkPage,
});

type State =
  | { kind: "verifying" }
  | { kind: "confirm" }
  | { kind: "totp" }
  | { kind: "expired" }
  | { kind: "error"; error: unknown };

function MagicLinkPage() {
  const version = useBranding().data?.version;
  const navigate = useNavigate();
  const verify = useVerifyMagicLink();
  // Read once, before the effect below clears the hash.
  const [token] = useState(() => magicLinkToken(window.location.hash));
  const [state, setState] = useState<State>(() =>
    token ? { kind: "verifying" } : { kind: "error", error: null },
  );
  const started = useRef(false);
  useDocumentTitle("Sign in");

  // Where the login page that asked for the link was going (Home elsewhere).
  const goOn = () => void navigate({ href: takeReturnTo(), replace: true });

  const run = (confirm: boolean) => {
    setState({ kind: "verifying" });
    verify.mutate(
      { token, confirm },
      {
        onSuccess: (res) => {
          if (isTotpRequired(res)) setState({ kind: "totp" });
          else if (res.user) goOn();
          else setState({ kind: "confirm" });
        },
        onError: (error) => setState({ kind: "error", error }),
      },
    );
  };

  // biome-ignore lint/correctness/useExhaustiveDependencies: runs once per page load (the token is single-use).
  useEffect(() => {
    if (started.current) return;
    started.current = true;
    const { pathname, search } = window.location;
    window.history.replaceState(window.history.state, "", pathname + search);
    if (token) run(false);
  }, []);

  if (state.kind === "confirm") {
    return (
      <LoginLayout
        version={version}
        title="Sign in on this device?"
        subtitle="This link was opened in a different browser than the one that asked for it."
      >
        <div className="flex flex-col gap-4">
          <div className="flex items-start gap-3 rounded-lg border bg-muted/40 px-4 py-3 text-muted-foreground text-sm">
            <ShieldAlertIcon aria-hidden="true" className="mt-0.5 size-5 shrink-0 text-amber-600" />
            <p>
              Only continue if you asked for this link yourself. You will be signed in here, in this
              browser.
            </p>
          </div>
          <Button size="lg" className="h-11 w-full" onClick={() => run(true)}>
            Sign in on this device
          </Button>
          <BackToLogin label="Cancel" />
        </div>
      </LoginLayout>
    );
  }

  if (state.kind === "totp") {
    return (
      <LoginLayout
        version={version}
        title="Two-factor authentication"
        subtitle="One more step to sign in."
      >
        <TotpStep
          onSignedIn={goOn}
          onExpired={() => setState({ kind: "expired" })}
          onCancel={() => void navigate({ to: "/login", replace: true })}
        />
      </LoginLayout>
    );
  }

  if (state.kind === "expired") {
    return (
      <LoginLayout version={version} title="Sign-in link" subtitle="Please sign in again.">
        <div className="flex flex-col gap-4">
          <FormAlert>{MFA_EXPIRED_MESSAGE}</FormAlert>
          <BackToLogin label="Back to sign in" />
        </div>
      </LoginLayout>
    );
  }

  if (state.kind === "error") {
    return (
      <LoginLayout version={version} title="Sign-in link" subtitle="This link can't be used.">
        <div className="flex flex-col gap-4">
          <FormAlert>
            {state.error
              ? signInErrorMessage(state.error, "link")
              : "This link is invalid, used or expired."}
          </FormAlert>
          <BackToLogin label="Back to sign in" />
        </div>
      </LoginLayout>
    );
  }

  return (
    <LoginLayout version={version} title="Signing you in" subtitle="Checking your sign-in link…">
      <p className="flex items-center gap-2 text-muted-foreground text-sm" aria-live="polite">
        <Loader2Icon aria-hidden="true" className="size-4 animate-spin" />
        One moment…
      </p>
    </LoginLayout>
  );
}

function BackToLogin({ label }: { label: string }) {
  return (
    <Button asChild variant="ghost" className="w-full">
      <Link to="/login" replace>
        <ArrowLeftIcon className="size-4" />
        {label}
      </Link>
    </Button>
  );
}
