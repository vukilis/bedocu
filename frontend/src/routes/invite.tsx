import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import ArrowLeftIcon from "lucide-react/icons/arrow-left";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { FormAlert, LoginLayout } from "@/features/auth/login-layout";
import { NewPasswordForm } from "@/features/auth/NewPasswordForm";
import { MFA_EXPIRED_MESSAGE, TotpStep } from "@/features/auth/TotpStep";
import { useDocumentTitle } from "@/features/branding/branding";
import { useAcceptInvite } from "@/lib/api/admin-users";
import { isTotpRequired, magicLinkToken } from "@/lib/api/auth";
import { useBranding } from "@/lib/api/branding";
import { isApiError } from "@/lib/api/client";
import { apiErrorMessage } from "@/lib/api/errors";

// An admin's invite (v6.0.0): /invite#<token>. The token sits in the
// fragment like a magic link's, so it never reaches a server log; the page
// drops it from the address bar on load. Setting the password signs in.
// A cold route like /login: icons and primitives by subpath only.
export const Route = createFileRoute("/invite")({
  component: InvitePage,
});

/** The message for a failed invite request. */
function inviteError(e: unknown): string {
  if (isApiError(e) && e.code === "invalid_code") {
    return "This invite link is invalid, used or expired. Ask your administrator for a new one.";
  }
  return apiErrorMessage(e, "Could not set the password.");
}

function InvitePage() {
  const version = useBranding().data?.version;
  const navigate = useNavigate();
  const accept = useAcceptInvite();
  const [token] = useState(() => magicLinkToken(window.location.hash));
  const [step, setStep] = useState<"form" | "totp" | "expired">("form");
  const cleared = useRef(false);
  useDocumentTitle("Set your password");

  useEffect(() => {
    if (cleared.current) return;
    cleared.current = true;
    const { pathname, search } = window.location;
    window.history.replaceState(window.history.state, "", pathname + search);
  }, []);

  const home = () => void navigate({ to: "/", replace: true });

  if (!token) {
    return (
      <LoginLayout version={version} title="Invite link" subtitle="This link can't be used.">
        <div className="flex flex-col gap-4">
          <FormAlert>This invite link is incomplete. Open the link from the email again.</FormAlert>
          <BackToLogin />
        </div>
      </LoginLayout>
    );
  }

  if (step === "totp") {
    return (
      <LoginLayout
        version={version}
        title="Two-factor authentication"
        subtitle="Your password is set. One more step to sign in."
      >
        <TotpStep
          onSignedIn={home}
          onExpired={() => setStep("expired")}
          onCancel={() => void navigate({ to: "/login", replace: true })}
        />
      </LoginLayout>
    );
  }

  if (step === "expired") {
    return (
      <LoginLayout version={version} title="Invite link" subtitle="Your password is set.">
        <div className="flex flex-col gap-4">
          <FormAlert>{MFA_EXPIRED_MESSAGE}</FormAlert>
          <BackToLogin />
        </div>
      </LoginLayout>
    );
  }

  return (
    <LoginLayout
      version={version}
      title="Set your password"
      subtitle="Choose a password for your account. You are signed in right after."
    >
      <div className="flex flex-col gap-4">
        <NewPasswordForm
          submitLabel={accept.isPending ? "Saving…" : "Set password and sign in"}
          pending={accept.isPending}
          error={accept.isError ? inviteError(accept.error) : null}
          onSubmit={({ password }) =>
            accept.mutate(
              { token, password },
              { onSuccess: (res) => (isTotpRequired(res) ? setStep("totp") : home()) },
            )
          }
        />
        <BackToLogin />
      </div>
    </LoginLayout>
  );
}

function BackToLogin() {
  return (
    <Button asChild variant="ghost" className="w-full">
      <Link to="/login" replace>
        <ArrowLeftIcon className="size-4" />
        Back to sign in
      </Link>
    </Button>
  );
}
