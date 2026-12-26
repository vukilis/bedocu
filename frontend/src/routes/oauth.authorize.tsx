// The OAuth consent page (v9.0.0): another app sends the user here to ask
// for access to their account. The server checks the request; this page shows
// it and sends the answer. A cold route outside the app shell
// (build/chunks.ts LIGHT_ROUTES): icons and primitives by subpath only.
import { createFileRoute, Link, redirect, useNavigate } from "@tanstack/react-router";
import CheckIcon from "lucide-react/icons/check";
import ExternalLinkIcon from "lucide-react/icons/external-link";
import Loader2Icon from "lucide-react/icons/loader-circle";
import LogOutIcon from "lucide-react/icons/log-out";
import XIcon from "lucide-react/icons/x";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { FormAlert, LoginLayout } from "@/features/auth/login-layout";
import { useDocumentTitle } from "@/features/branding/branding";
import { AppLogo } from "@/features/oauth/AppLogo";
import { isWebUrl, redirectTarget, scopeLines } from "@/features/oauth/consent";
import { authorizePath, decodeQuery, encodeQuery, requestQuery } from "@/features/oauth/query";
import { applyBranding, DEFAULT_BRAND_NAME } from "@/features/theme/appearance";
import { avatarColor, initials } from "@/features/topnav/avatar";
import { meQueryOptions, useLogout, useMe } from "@/lib/api/auth";
import { useBranding } from "@/lib/api/branding";
import { isApiError } from "@/lib/api/client";
import { useDecideOAuth, useOAuthRequest } from "@/lib/api/oauth";
import type { OAuthDecision, OAuthRequest, User } from "@/lib/api/types";

interface AuthorizeSearch {
  /** The app's query string, see encodeQuery. */
  params?: string;
}

export const Route = createFileRoute("/oauth/authorize")({
  validateSearch: (search: Record<string, unknown>): AuthorizeSearch =>
    // An app's own request may have a "params" too; it always has a client_id.
    typeof search.params === "string" && !("client_id" in search) ? { params: search.params } : {},
  beforeLoad: async ({ context, location, search }) => {
    if (search.params === undefined) {
      throw redirect({
        to: "/oauth/authorize",
        search: { params: encodeQuery(requestQuery(location.searchStr)) },
        replace: true,
      });
    }
    const here = authorizePath(search.params);
    const user = await context.queryClient.ensureQueryData(meQueryOptions);
    if (!user) throw redirect({ to: "/login", search: { redirect: here }, replace: true });
    if (user.must_change_password) {
      throw redirect({ to: "/change-password", search: { redirect: here }, replace: true });
    }
  },
  component: AuthorizePage,
});

function AuthorizePage() {
  const { params = "" } = Route.useSearch();
  const query = decodeQuery(params);
  const me = useMe().data ?? null;
  const version = useBranding().data?.version;
  const request = useOAuthRequest(query);
  const decide = useDecideOAuth(query);
  const [leaving, setLeaving] = useState(false);
  const started = useRef(false);
  useDocumentTitle("Allow access");

  const leave = (url: string) => {
    if (!isWebUrl(url)) return;
    setLeaving(true);
    // replace: Back must not end on an answered request.
    window.location.replace(url);
  };
  const send = (decision: OAuthDecision["decision"]) =>
    decide.mutate(decision, {
      onSuccess: (res) => leave(res.redirect_to),
      onError: (e) => {
        // The remembered consent is gone meanwhile: ask.
        if (isApiError(e) && e.code === "consent_required") void request.refetch();
      },
    });

  // Nothing to ask: the app has to hear about an error, or the user allowed
  // the same access earlier.
  const data = request.data;
  // biome-ignore lint/correctness/useExhaustiveDependencies: once per request.
  useEffect(() => {
    if (!data || started.current) return;
    if (data.redirect_to) {
      started.current = true;
      leave(data.redirect_to);
    } else if (data.consented) {
      started.current = true;
      send("continue");
    }
  }, [data]);

  if (request.isError) {
    const refused = isApiError(request.error) && request.error.code === "invalid_oauth_request";
    return (
      <LoginLayout
        version={version}
        title="This request can't be used"
        subtitle="An application sent you here, but something is wrong with its link."
      >
        <div className="flex flex-col gap-4">
          <FormAlert>
            {refused
              ? request.error.message
              : "Could not check the request. Please try again from the application."}
          </FormAlert>
          {refused && (
            <p className="text-muted-foreground text-sm">
              Nothing was shared. If you trust the application, tell its developer or your
              administrator what it says above.
            </p>
          )}
          <Home />
        </div>
      </LoginLayout>
    );
  }

  const failed =
    decide.isError && !(isApiError(decide.error) && decide.error.code === "consent_required");
  if (request.isPending || leaving || data?.redirect_to || (data?.consented && !failed)) {
    return (
      <LoginLayout
        version={version}
        title={data?.app.name ? `Continue to ${data.app.name}` : "Allow access?"}
        subtitle={leaving ? "Taking you back to the application…" : "Checking the request…"}
      >
        <p className="flex items-center gap-2 text-muted-foreground text-sm" aria-live="polite">
          <Loader2Icon aria-hidden="true" className="size-4 animate-spin" />
          One moment…
        </p>
      </LoginLayout>
    );
  }

  return (
    <LoginLayout
      version={version}
      title="Allow access?"
      subtitle="An application asks to use bedocu as you."
    >
      <Consent
        request={request.data}
        user={me}
        params={params}
        pending={decide.isPending ? decide.variables : null}
        failed={failed}
        onAnswer={send}
      />
    </LoginLayout>
  );
}

function Consent({
  request: r,
  user,
  params,
  pending,
  failed,
  onAnswer,
}: {
  request: OAuthRequest;
  user: User | null;
  params: string;
  pending: OAuthDecision["decision"] | null;
  failed: boolean;
  onAnswer: (decision: "allow" | "deny") => void;
}) {
  const target = redirectTarget(r.redirect_uri);
  const lines = scopeLines(r.scopes, r.granted);
  const busy = pending !== null;
  return (
    <div className="flex flex-col gap-5">
      <div className="flex items-center gap-3">
        <AppLogo url={r.app.logo_url} className="size-12" />
        <div className="flex min-w-0 flex-col">
          <span className="break-words font-medium text-lg leading-tight">{r.app.name}</span>
          <span className="text-muted-foreground text-xs">
            Added by an administrator here. bedocu does not check who runs it.
          </span>
        </div>
      </div>

      {user && <Account user={user} params={params} disabled={busy} />}

      <section className="flex flex-col gap-2" aria-labelledby="oauth-access">
        <h2 id="oauth-access" className="font-medium text-sm">
          It will be able to use, as you:
        </h2>
        <ul className="flex flex-col divide-y rounded-lg border">
          {lines.map((l) => (
            <li key={l.scope} className="flex items-start gap-3 px-3 py-2">
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="flex flex-wrap items-center gap-2 text-sm">
                  {l.label}
                  {l.added && (
                    <span className="rounded-full bg-primary/10 px-2 py-px text-primary text-xs">
                      New
                    </span>
                  )}
                </span>
                <span className="text-muted-foreground text-xs">{l.hint}</span>
              </span>
              <span
                className={`shrink-0 text-xs leading-5 ${l.write ? "font-medium text-amber-700 dark:text-amber-400" : "text-muted-foreground"}`}
              >
                {l.write ? "Read and change" : "Read"}
              </span>
            </li>
          ))}
        </ul>
        <p className="text-muted-foreground text-xs">
          Never more than you can do yourself, and not your password, your sign-in methods or
          anything in Admin. You can end this any time in Settings → Authorized apps.
        </p>
      </section>

      <p className="flex items-start gap-2 text-sm">
        <ExternalLinkIcon
          aria-hidden="true"
          className="mt-0.5 size-4 shrink-0 text-muted-foreground"
        />
        <span className="min-w-0">
          Next you go to <strong className="break-all font-medium">{target.host}</strong>
          {target.local && ", an application on this device"}.
        </span>
      </p>

      {failed && <FormAlert>Could not send your answer. Please try again.</FormAlert>}
      <div className="grid grid-cols-2 gap-3">
        <Button
          type="button"
          variant="outline"
          size="lg"
          className="h-11"
          disabled={busy}
          onClick={() => onAnswer("deny")}
        >
          <XIcon className="size-4" />
          Deny
        </Button>
        <Button
          type="button"
          size="lg"
          className="h-11"
          disabled={busy}
          onClick={() => onAnswer("allow")}
        >
          {pending === "allow" ? (
            <Loader2Icon className="size-4 animate-spin" />
          ) : (
            <CheckIcon className="size-4" />
          )}
          Allow
        </Button>
      </div>
    </div>
  );
}

/** Whose account the app gets, and a way to pick another one. */
function Account({ user, params, disabled }: { user: User; params: string; disabled: boolean }) {
  const navigate = useNavigate();
  const logout = useLogout();
  const name = user.display_name || user.username;
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-lg border px-3 py-2.5">
      <span
        aria-hidden="true"
        className={`relative flex size-9 shrink-0 items-center justify-center overflow-hidden rounded-full font-medium text-sm text-white ${avatarColor(user.username)}`}
      >
        {initials(name)}
        {user.avatar_url && (
          <img src={user.avatar_url} alt="" className="absolute inset-0 size-full object-cover" />
        )}
      </span>
      <div className="flex min-w-24 flex-1 flex-col">
        <span className="text-muted-foreground text-xs">Signed in as</span>
        <span className="truncate font-medium text-sm">@{user.username}</span>
      </div>
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={disabled || logout.isPending}
        onClick={() =>
          logout.mutate(undefined, {
            onSettled: () => {
              applyBranding({ name: DEFAULT_BRAND_NAME, logoUrl: null });
              navigate({
                to: "/login",
                search: { redirect: authorizePath(params) },
                replace: true,
              });
            },
          })
        }
      >
        <LogOutIcon className="size-4" />
        Use another account
      </Button>
    </div>
  );
}

function Home() {
  return (
    <Button asChild variant="ghost" className="w-full">
      <Link to="/">Go to bedocu</Link>
    </Button>
  );
}
