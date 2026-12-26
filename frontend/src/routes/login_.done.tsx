import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import ArrowLeftIcon from "lucide-react/icons/arrow-left";
import Loader2Icon from "lucide-react/icons/loader-circle";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { FormAlert, LoginLayout } from "@/features/auth/login-layout";
import { externalSignInMessage } from "@/features/auth/sign-in-errors";
import { useDocumentTitle } from "@/features/branding/branding";
import {
  AUTH_CHANNEL,
  type AuthChannelMessage,
  fetchMe,
  lastAuthProvider,
  safeRedirect,
  stashLinkError,
  takeReturnTo,
  useAdoptSession,
} from "@/lib/api/auth";
import { useBranding } from "@/lib/api/branding";

// Where an SSO sign-in (or link) ends: the backend redirects here with
// ?status=ok|error&error=<code>&popup=1&redirect=<path>. In the popup the page
// tells the login page over BroadcastChannel (COOP severs window.opener) and
// tries to close itself; in a full-page flow it goes on to the target.

interface DoneSearch {
  status: "ok" | "error";
  error?: string;
  popup: boolean;
  redirect?: string;
}

export const Route = createFileRoute("/login_/done")({
  validateSearch: (search: Record<string, unknown>): DoneSearch => ({
    status: search.status === "ok" ? "ok" : "error",
    ...(typeof search.error === "string" && search.error ? { error: search.error } : {}),
    popup: search.popup === 1 || search.popup === "1" || search.popup === true,
    ...(typeof search.redirect === "string" ? { redirect: search.redirect } : {}),
  }),
  component: DonePage,
});

function DonePage() {
  const search = Route.useSearch();
  const version = useBranding().data?.version;
  const navigate = useNavigate();
  const adopt = useAdoptSession();
  const [failed, setFailed] = useState(false);
  const started = useRef(false);
  useDocumentTitle("Sign in");

  // biome-ignore lint/correctness/useExhaustiveDependencies: runs once per page load.
  useEffect(() => {
    if (started.current) return;
    started.current = true;
    if (search.popup) {
      const msg: AuthChannelMessage =
        search.status === "ok" ? { status: "ok" } : { status: "error", error: search.error };
      if (typeof BroadcastChannel !== "undefined") {
        const channel = new BroadcastChannel(AUTH_CHANNEL);
        channel.postMessage(msg);
        channel.close();
      }
      window.close();
      return;
    }
    if (search.status === "error") {
      const code = search.error ?? "";
      // Still signed in: a failed link from Settings goes back there with
      // its error; otherwise the login page shows it.
      fetchMe()
        .catch(() => null)
        .then((user) => {
          if (user) {
            stashLinkError(code || "unknown");
            void navigate({ href: safeRedirect(search.redirect), replace: true });
          } else {
            void navigate({
              to: "/login",
              search: {
                ...(code ? { error: code } : {}),
                ...(search.redirect ? { redirect: search.redirect } : {}),
              },
              replace: true,
            });
          }
        });
      return;
    }
    // A link from Settings comes back signed in already; a sign-in needs the
    // new session in the cache before the app shell checks it.
    adopt()
      .then((user) => {
        // The server drops a target that is too long for its cookie.
        const target = search.redirect ? safeRedirect(search.redirect) : takeReturnTo();
        if (user) void navigate({ href: target, replace: true });
        else setFailed(true);
      })
      .catch(() => setFailed(true));
  }, []);

  // Popup fallback: COOP may keep window.close() from working.
  if (search.popup) {
    const ok = search.status === "ok";
    return (
      <LoginLayout
        version={version}
        title={ok ? "Signed in" : "Sign-in failed"}
        subtitle={ok ? "You can close this window." : "You can close this window and try again."}
      >
        {!ok && <FormAlert>{externalSignInMessage(search.error, lastAuthProvider())}</FormAlert>}
      </LoginLayout>
    );
  }

  if (failed) {
    return (
      <LoginLayout version={version} title="Sign-in failed" subtitle="Something went wrong.">
        <div className="flex flex-col gap-4">
          <FormAlert>{externalSignInMessage(undefined, lastAuthProvider())}</FormAlert>
          <Button asChild variant="ghost" className="w-full">
            <Link to="/login" replace>
              <ArrowLeftIcon className="size-4" />
              Back to sign in
            </Link>
          </Button>
        </div>
      </LoginLayout>
    );
  }

  return (
    <LoginLayout version={version} title="Signing you in" subtitle="One moment…">
      <p className="flex items-center gap-2 text-muted-foreground text-sm" aria-live="polite">
        <Loader2Icon aria-hidden="true" className="size-4 animate-spin" />
        One moment…
      </p>
    </LoginLayout>
  );
}
