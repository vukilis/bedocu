import { useQuery } from "@tanstack/react-query";
import { createFileRoute, Link, redirect, useNavigate } from "@tanstack/react-router";
import ArrowLeftIcon from "lucide-react/icons/arrow-left";
import ArrowRightIcon from "lucide-react/icons/arrow-right";
import EyeIcon from "lucide-react/icons/eye";
import EyeOffIcon from "lucide-react/icons/eye-off";
import Loader2Icon from "lucide-react/icons/loader-circle";
import LockKeyholeIcon from "lucide-react/icons/lock-keyhole";
import ShieldAlertIcon from "lucide-react/icons/shield-alert";
import UserRoundIcon from "lucide-react/icons/user-round";
import { type FormEvent, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { FormAlert, LoginLayout } from "@/features/auth/login-layout";
import { useDocumentTitle } from "@/features/branding/branding";
import { authMethodsQueryOptions, meQueryOptions, safeRedirect, useSignup } from "@/lib/api/auth";
import { useBranding } from "@/lib/api/branding";
import { isApiError } from "@/lib/api/client";
import { apiErrorMessage } from "@/lib/api/errors";

interface SignupSearch {
  redirect?: string;
}

// Self sign-up (BEDOCU_AUTH_SIGNUP). A cold route like /login: icons and
// primitives by subpath only (build/chunks.ts).
export const Route = createFileRoute("/signup")({
  validateSearch: (search: Record<string, unknown>): SignupSearch =>
    typeof search.redirect === "string" ? { redirect: search.redirect } : {},
  beforeLoad: async ({ context, search }) => {
    // Already logged in: nothing to sign up for.
    const user = await context.queryClient.ensureQueryData(meQueryOptions);
    if (user) throw redirect({ href: safeRedirect(search.redirect), replace: true });
  },
  loader: ({ context }) =>
    context.queryClient.ensureQueryData(authMethodsQueryOptions).catch(() => undefined),
  component: SignupPage,
});

const inputIcon =
  "pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground";

function SignupPage() {
  const search = Route.useSearch();
  const navigate = useNavigate();
  const version = useBranding().data?.version;
  const methods = useQuery(authMethodsQueryOptions);
  useDocumentTitle("Create account");

  const loginSearch = search.redirect ? { redirect: search.redirect } : {};
  // Server unreachable: show the form; its submit reports the network error.
  const enabled = methods.data ? methods.data.signup : !methods.isSuccess;

  return (
    <LoginLayout
      version={version}
      title="Create an account"
      subtitle="Choose a username and password to get started."
    >
      {enabled ? (
        <div className="flex flex-col gap-6">
          <SignupForm
            onSignedUp={() => navigate({ href: safeRedirect(search.redirect), replace: true })}
          />
          <p className="text-center text-muted-foreground text-sm">
            Already have an account?{" "}
            <Link
              to="/login"
              search={loginSearch}
              className="font-medium text-primary underline-offset-4 hover:underline"
            >
              Sign in
            </Link>
          </p>
        </div>
      ) : (
        <div className="flex flex-col gap-5">
          <div
            role="alert"
            className="flex items-start gap-3 rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-sm"
          >
            <ShieldAlertIcon aria-hidden="true" className="mt-0.5 size-5 shrink-0 text-amber-600" />
            <div className="flex flex-col gap-1">
              <p className="font-medium">Sign-up is not enabled</p>
              <p className="text-muted-foreground">
                Ask an administrator to create an account for you.
              </p>
            </div>
          </div>
          <Button asChild variant="outline" className="h-11 w-full">
            <Link to="/login" search={loginSearch}>
              <ArrowLeftIcon className="size-4" />
              Back to sign in
            </Link>
          </Button>
        </div>
      )}
    </LoginLayout>
  );
}

function SignupForm({ onSignedUp }: { onSignedUp: () => void }) {
  const signup = useSignup();
  const [showPassword, setShowPassword] = useState(false);
  const [mismatch, setMismatch] = useState(false);

  const error = signup.error;
  const usernameTaken = isApiError(error) && error.code === "username_taken";

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    const password = String(form.get("password") ?? "");
    if (password !== String(form.get("confirm") ?? "")) {
      signup.reset();
      setMismatch(true);
      return;
    }
    setMismatch(false);
    const displayName = String(form.get("display_name") ?? "").trim();
    signup.mutate(
      {
        username: String(form.get("username") ?? "").trim(),
        password,
        ...(displayName ? { display_name: displayName } : {}),
      },
      { onSuccess: onSignedUp },
    );
  }

  return (
    <form className="flex flex-col gap-5" onSubmit={onSubmit}>
      <div className="flex flex-col gap-2">
        <Label htmlFor="username">Username</Label>
        <div className="relative">
          <UserRoundIcon aria-hidden="true" className={inputIcon} />
          <Input
            id="username"
            name="username"
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            required
            autoFocus
            aria-invalid={usernameTaken || undefined}
            aria-describedby={usernameTaken ? "username-error" : undefined}
            className="h-11 pl-9"
          />
        </div>
        {usernameTaken && (
          <p id="username-error" className="text-destructive text-sm">
            This username is already taken.
          </p>
        )}
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor="display_name">
          Display name <span className="font-normal text-muted-foreground">(optional)</span>
        </Label>
        <Input id="display_name" name="display_name" autoComplete="name" className="h-11" />
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor="password">Password</Label>
        <div className="relative">
          <LockKeyholeIcon aria-hidden="true" className={inputIcon} />
          <Input
            id="password"
            name="password"
            type={showPassword ? "text" : "password"}
            autoComplete="new-password"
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
      <div className="flex flex-col gap-2">
        <Label htmlFor="confirm">Confirm password</Label>
        <div className="relative">
          <LockKeyholeIcon aria-hidden="true" className={inputIcon} />
          <Input
            id="confirm"
            name="confirm"
            type={showPassword ? "text" : "password"}
            autoComplete="new-password"
            required
            aria-invalid={mismatch || undefined}
            onChange={() => setMismatch(false)}
            className="h-11 pl-9"
          />
        </div>
      </div>
      {mismatch && <FormAlert>The passwords don't match.</FormAlert>}
      {signup.isError && !usernameTaken && (
        <FormAlert>{apiErrorMessage(signup.error, "Could not create the account.")}</FormAlert>
      )}
      <Button
        type="submit"
        size="lg"
        className="group mt-1 h-11 w-full"
        disabled={signup.isPending}
      >
        {signup.isPending ? (
          <>
            <Loader2Icon className="size-4 animate-spin" />
            Creating account…
          </>
        ) : (
          <>
            Create account
            <ArrowRightIcon className="size-4 transition-transform group-hover:translate-x-0.5" />
          </>
        )}
      </Button>
    </form>
  );
}
