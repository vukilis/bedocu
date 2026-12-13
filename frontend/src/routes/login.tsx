import { createFileRoute, redirect, useNavigate } from "@tanstack/react-router";
import type { FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  useDocumentTitle,
  useWorkspaceBranding,
  WorkspaceLogo,
} from "@/features/branding/branding";
import { PublicThemeSync } from "@/features/theme/theme-provider";
import { meQueryOptions, safeRedirect, useLogin } from "@/lib/api/auth";
import { isApiError } from "@/lib/api/client";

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

function LoginPage() {
  const search = Route.useSearch();
  const navigate = useNavigate();
  const login = useLogin();
  const { name, description, logoUrl } = useWorkspaceBranding();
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
    <main className="flex min-h-svh items-center justify-center bg-muted/40 p-6">
      <PublicThemeSync />
      <Card className="w-full max-w-sm">
        <CardHeader>
          <div className="flex items-center gap-3">
            <WorkspaceLogo logoUrl={logoUrl} className="size-9" />
            <CardTitle className="min-w-0 break-words text-xl">{name}</CardTitle>
          </div>
          {description && <p className="whitespace-pre-line break-words text-sm">{description}</p>}
          <CardDescription>Sign in to your account</CardDescription>
        </CardHeader>
        <CardContent>
          <form className="flex flex-col gap-4" onSubmit={onSubmit}>
            <div className="flex flex-col gap-2">
              <Label htmlFor="username">Username</Label>
              <Input
                id="username"
                name="username"
                autoComplete="username"
                autoCapitalize="none"
                spellCheck={false}
                required
                autoFocus
              />
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="password">Password</Label>
              <Input
                id="password"
                name="password"
                type="password"
                autoComplete="current-password"
                required
              />
            </div>
            {login.isError && (
              <p role="alert" className="text-destructive text-sm">
                {errorMessage(login.error)}
              </p>
            )}
            <Button type="submit" className="w-full" disabled={login.isPending}>
              {login.isPending ? "Signing in…" : "Sign in"}
            </Button>
          </form>
        </CardContent>
      </Card>
    </main>
  );
}
