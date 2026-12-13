import { createFileRoute, redirect, useNavigate } from "@tanstack/react-router";
import ArrowRightIcon from "lucide-react/icons/arrow-right";
import CircleAlertIcon from "lucide-react/icons/circle-alert";
import EyeIcon from "lucide-react/icons/eye";
import EyeOffIcon from "lucide-react/icons/eye-off";
import Loader2Icon from "lucide-react/icons/loader-circle";
import LockKeyholeIcon from "lucide-react/icons/lock-keyhole";
import UserRoundIcon from "lucide-react/icons/user-round";
import { type FormEvent, useState } from "react";
import { Logo } from "@/components/logo";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useDocumentTitle } from "@/features/branding/branding";
import { PublicThemeSync } from "@/features/theme/theme-provider";
import { meQueryOptions, safeRedirect, useLogin } from "@/lib/api/auth";
import { useBranding } from "@/lib/api/branding";
import { isApiError } from "@/lib/api/client";

/**
 * What the app is: the fixed line under the name on the login page (same text
 * as prefs.DefaultBrandDescription in Go). The login page's logo (the
 * built-in mark) and description are not editable; users change their own
 * inside the app. Its colours follow the user's palette (PublicThemeSync).
 */
const APP_DESCRIPTION =
  "BeDocu is a self-hosted web app for writing project documentation in Markdown";

interface LoginSearch {
  redirect?: string;
}

export const Route = createFileRoute("/login")({
  validateSearch: (search: Record<string, unknown>): LoginSearch =>
    typeof search.redirect === "string" ? { redirect: search.redirect } : {},
  beforeLoad: async ({ context, search }) => {
    // Already logged in: skip the form.
    const user = await context.queryClient.ensureQueryData(meQueryOptions);
    if (user) throw redirect({ href: safeRedirect(search.redirect), replace: true });
  },
  component: LoginPage,
});

function errorMessage(error: unknown): string {
  if (!isApiError(error)) return "Could not sign in. Please try again.";
  switch (error.code) {
    case "invalid_credentials":
      return "Invalid username or password.";
    case "too_many_requests":
      return "Too many login attempts. Please wait a few minutes and try again.";
    case "account_disabled":
      return "This account is disabled. Contact an administrator.";
    case "network_error":
      return "Cannot reach the server. Check your connection.";
    default:
      return "Could not sign in. Please try again.";
  }
}

/** Soft glow and dot grid behind the brand, in the accent colour. */
function Backdrop() {
  return (
    <div aria-hidden="true" className="pointer-events-none absolute inset-0 overflow-hidden">
      <div className="absolute -top-1/4 -left-1/4 size-[70vmax] rounded-full bg-primary/[0.07] blur-3xl" />
      <div className="absolute -right-1/4 -bottom-1/3 size-[55vmax] rounded-full bg-primary/[0.05] blur-3xl" />
      <div className="absolute inset-0 bg-[radial-gradient(var(--color-foreground)_1px,transparent_1px)] [mask-image:radial-gradient(ellipse_at_center,black_20%,transparent_75%)] bg-size-[22px_22px] opacity-[0.07]" />
    </div>
  );
}

function VersionBadge({ version }: { version?: string }) {
  if (!version) return null;
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full border bg-background/60 px-2.5 py-0.5 font-medium font-mono text-muted-foreground text-xs backdrop-blur">
      <span className="size-1.5 rounded-full bg-emerald-500" />
      {version}
    </span>
  );
}

function LoginPage() {
  const search = Route.useSearch();
  const navigate = useNavigate();
  const login = useLogin();
  const version = useBranding().data?.version;
  const [showPassword, setShowPassword] = useState(false);
  useDocumentTitle("Sign in");

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    login.mutate(
      {
        username: String(form.get("username") ?? ""),
        password: String(form.get("password") ?? ""),
      },
      { onSuccess: () => navigate({ href: safeRedirect(search.redirect), replace: true }) },
    );
  }

  return (
    <main className="relative grid min-h-svh bg-background lg:grid-cols-[1.1fr_1fr]">
      <PublicThemeSync keepPersonal />

      {/* Brand panel: the logo, name and description, side by side with the form on lg+. */}
      <section className="relative flex flex-col items-center justify-center overflow-hidden border-b px-6 pt-14 pb-10 text-center lg:border-r lg:border-b-0 lg:bg-muted/30 lg:px-16 lg:py-16">
        <Backdrop />
        <div className="relative flex max-w-md flex-col items-center">
          <div className="relative">
            <div
              aria-hidden="true"
              className="absolute inset-0 scale-125 rounded-[28%] bg-primary/25 blur-2xl"
            />
            <div className="relative rounded-[26%] bg-background/70 p-3 shadow-lg ring-1 ring-border backdrop-blur lg:p-4">
              <Logo className="size-16 rounded-[22%] lg:size-24" />
            </div>
          </div>
          <h1 className="mt-6 break-words font-semibold text-3xl tracking-tight lg:mt-8 lg:text-5xl">
            BeDocu
          </h1>
          <p className="mt-3 whitespace-pre-line break-words text-muted-foreground lg:mt-4 lg:text-lg lg:leading-relaxed">
            {APP_DESCRIPTION}
          </p>
        </div>
        <div className="relative mt-8 hidden lg:absolute lg:bottom-8 lg:block">
          <VersionBadge version={version} />
        </div>
      </section>

      {/* Sign-in form. */}
      <section className="relative flex flex-col items-center justify-center px-6 py-10 lg:px-16">
        <div className="w-full max-w-sm">
          <div className="mb-8">
            <h2 className="font-semibold text-2xl tracking-tight">Welcome back</h2>
            <p className="mt-1.5 text-muted-foreground text-sm">
              Sign in to your account to continue.
            </p>
          </div>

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
                  autoComplete="username"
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
                  {showPassword ? (
                    <EyeOffIcon className="size-4" />
                  ) : (
                    <EyeIcon className="size-4" />
                  )}
                </button>
              </div>
            </div>
            {login.isError && (
              <p
                role="alert"
                className="flex items-start gap-2 rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-destructive text-sm"
              >
                <CircleAlertIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
                {errorMessage(login.error)}
              </p>
            )}
            <Button
              type="submit"
              size="lg"
              className="group mt-1 h-11 w-full"
              disabled={login.isPending}
            >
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
        </div>

        <footer className="mt-12 flex items-center gap-2 text-muted-foreground text-xs lg:absolute lg:bottom-8 lg:mt-0">
          <span className="lg:hidden">
            <VersionBadge version={version} />
          </span>
          <span>Self-hosted · Markdown documentation</span>
        </footer>
      </section>
    </main>
  );
}
