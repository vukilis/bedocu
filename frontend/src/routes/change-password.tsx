import { useQueryClient } from "@tanstack/react-query";
import { createFileRoute, redirect, useNavigate } from "@tanstack/react-router";
import LogOutIcon from "lucide-react/icons/log-out";
import { Button } from "@/components/ui/button";
import { LoginLayout } from "@/features/auth/login-layout";
import { NewPasswordForm } from "@/features/auth/NewPasswordForm";
import { useDocumentTitle } from "@/features/branding/branding";
import { useChangePassword } from "@/lib/api/account";
import { meQueryOptions, safeRedirect, useLogout } from "@/lib/api/auth";
import { useBranding } from "@/lib/api/branding";
import { apiErrorMessage } from "@/lib/api/errors";
import { queryKeys } from "@/lib/api/keys";
import type { User } from "@/lib/api/types";

interface ChangePasswordSearch {
  redirect?: string;
}

// An admin asked this user for a new password (v6.0.0): until it is set the
// server answers every other request with 403 password_change_required, so
// the app sends the user here (routes/_app.tsx, main.tsx). A cold route
// like /login: icons and primitives by subpath only (build/chunks.ts).
export const Route = createFileRoute("/change-password")({
  validateSearch: (search: Record<string, unknown>): ChangePasswordSearch =>
    typeof search.redirect === "string" ? { redirect: search.redirect } : {},
  beforeLoad: async ({ context, search }) => {
    const user = await context.queryClient.ensureQueryData(meQueryOptions);
    if (!user) throw redirect({ to: "/login", replace: true });
    if (!user.must_change_password) {
      throw redirect({ href: safeRedirect(search.redirect), replace: true });
    }
    return { user };
  },
  component: ChangePasswordPage,
});

function ChangePasswordPage() {
  const { user } = Route.useRouteContext();
  const search = Route.useSearch();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const version = useBranding().data?.version;
  const change = useChangePassword();
  const logout = useLogout();
  useDocumentTitle("Set a new password");

  return (
    <LoginLayout
      version={version}
      title="Set a new password"
      subtitle={`An administrator asked you, ${user.username}, to choose a new password before you continue.`}
    >
      <div className="flex flex-col gap-4">
        <NewPasswordForm
          withCurrent
          submitLabel={change.isPending ? "Saving…" : "Save and continue"}
          pending={change.isPending}
          error={
            change.isError ? apiErrorMessage(change.error, "Could not change the password.") : null
          }
          onSubmit={({ current, password }) =>
            change.mutate(
              { current_password: current, new_password: password },
              {
                onSuccess: () => {
                  queryClient.setQueryData<User | null>(queryKeys.me, (u) =>
                    u ? { ...u, must_change_password: false } : u,
                  );
                  void navigate({ href: safeRedirect(search.redirect), replace: true });
                },
              },
            )
          }
        />
        <Button
          variant="ghost"
          className="w-full"
          disabled={logout.isPending}
          onClick={() =>
            logout.mutate(undefined, {
              onSettled: () => void navigate({ to: "/login", search, replace: true }),
            })
          }
        >
          <LogOutIcon className="size-4" />
          Sign out
        </Button>
      </div>
    </LoginLayout>
  );
}
