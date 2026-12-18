// The QR sign-in approval page (v5.1.0): a signed-in device opens it by
// scanning the login page's code and approves or denies that sign-in. A cold
// route outside the app shell (build/chunks.ts LIGHT_ROUTES): icons and
// primitives by subpath only.
import { useQuery } from "@tanstack/react-query";
import { createFileRoute, Link, redirect, useNavigate } from "@tanstack/react-router";
import CheckIcon from "lucide-react/icons/check";
import ClockIcon from "lucide-react/icons/clock-3";
import GlobeIcon from "lucide-react/icons/globe";
import Loader2Icon from "lucide-react/icons/loader-circle";
import LogOutIcon from "lucide-react/icons/log-out";
import MapPinIcon from "lucide-react/icons/map-pin";
import MonitorIcon from "lucide-react/icons/monitor";
import ShieldAlertIcon from "lucide-react/icons/shield-alert";
import XIcon from "lucide-react/icons/x";
import { type ReactNode, useState } from "react";
import { Button } from "@/components/ui/button";
import { FormAlert, LoginLayout } from "@/features/auth/login-layout";
import { type QrAnswer, readQrAnswer, writeQrAnswer } from "@/features/auth/qr-state";
import { useDocumentTitle } from "@/features/branding/branding";
import { applyBranding, DEFAULT_BRAND_NAME } from "@/features/theme/appearance";
import { avatarColor, initials } from "@/features/topnav/avatar";
import {
  fetchQrRequest,
  meQueryOptions,
  useAnswerQrRequest,
  useLogout,
  useMe,
} from "@/lib/api/auth";
import { useBranding } from "@/lib/api/branding";
import { isApiError } from "@/lib/api/client";
import { queryKeys } from "@/lib/api/keys";
import type { User } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";

export const Route = createFileRoute("/qr/$id")({
  beforeLoad: async ({ context, location }) => {
    const user = await context.queryClient.ensureQueryData(meQueryOptions);
    if (!user) throw redirect({ to: "/login", search: { redirect: location.href } });
  },
  component: QrApprovePage,
});

function QrApprovePage() {
  const { id } = Route.useParams();
  const me = useMe().data ?? null;
  const version = useBranding().data?.version;
  useDocumentTitle("Approve sign-in");
  // An answer this tab already sent survives a reload (phones reload tabs
  // they put in the background); the request itself is used by then.
  const [answered, setAnswered] = useState<QrAnswer | null>(() => readQrAnswer(id));
  const request = useQuery({
    queryKey: queryKeys.qrRequest(id),
    queryFn: ({ signal }) => fetchQrRequest(id, signal),
    retry: false,
    staleTime: Number.POSITIVE_INFINITY,
    refetchOnWindowFocus: false,
    enabled: answered === null,
  });
  const answer = useAnswerQrRequest(id);
  const send = (a: QrAnswer) =>
    answer.mutate(a, {
      onSuccess: () => {
        writeQrAnswer(id, a);
        setAnswered(a);
      },
    });

  if (answered !== null) {
    const approved = answered === "approve";
    return (
      <LoginLayout
        version={version}
        title={approved ? "Sign-in approved" : "Sign-in denied"}
        subtitle={
          approved
            ? `The other device is now signed in as ${me?.username ?? "you"}.`
            : "The other device was not signed in."
        }
      >
        <Done />
      </LoginLayout>
    );
  }

  if (request.isPending) {
    return (
      <LoginLayout version={version} title="Approve sign-in?" subtitle="Loading the request…">
        <p className="flex items-center gap-2 text-muted-foreground text-sm" aria-live="polite">
          <Loader2Icon aria-hidden="true" className="size-4 animate-spin" />
          One moment…
        </p>
      </LoginLayout>
    );
  }

  if (request.isError) {
    const gone = isApiError(request.error) && request.error.status === 404;
    return (
      <LoginLayout
        version={version}
        title="Approve sign-in?"
        subtitle="This request can't be used."
      >
        <div className="flex flex-col gap-4">
          <FormAlert>
            {gone
              ? "This sign-in request has expired or was already used."
              : "Could not load the sign-in request. Please try again."}
          </FormAlert>
          <Done />
        </div>
      </LoginLayout>
    );
  }

  const r = request.data;
  const answerError = answer.isError
    ? isApiError(answer.error) && answer.error.status === 404
      ? "This sign-in request has expired or was already used."
      : "Could not send your answer. Please try again."
    : null;

  return (
    <LoginLayout
      version={version}
      title="Approve sign-in?"
      subtitle="A device asks to sign in to your account."
    >
      <div className="flex flex-col gap-5">
        {me && <SigningInAs user={me} disabled={answer.isPending} />}
        <dl className="flex flex-col gap-3 rounded-lg border bg-muted/40 px-4 py-3 text-sm">
          <Detail icon={<MonitorIcon className="size-4" />} label="Device">
            {[r.browser, r.os].filter(Boolean).join(" on ") || "Unknown"}
          </Detail>
          <Detail icon={<GlobeIcon className="size-4" />} label="IP address">
            <span className="font-mono">{r.ip || "Unknown"}</span>
          </Detail>
          <Detail icon={<MapPinIcon className="size-4" />} label="Location">
            {r.location || "Unknown"}
          </Detail>
          <Detail icon={<ClockIcon className="size-4" />} label="Requested">
            {formatDateTime(r.created_at)}
          </Detail>
        </dl>
        <div
          role="note"
          className="flex items-start gap-3 rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-sm"
        >
          <ShieldAlertIcon aria-hidden="true" className="mt-0.5 size-5 shrink-0 text-amber-600" />
          <p>
            Only approve if you are signing in on that device yourself, right now. Someone who sent
            you this link or code could take over your account.
          </p>
        </div>
        {answerError && <FormAlert>{answerError}</FormAlert>}
        <div className="grid grid-cols-2 gap-3">
          <Button
            type="button"
            variant="outline"
            size="lg"
            className="h-11"
            disabled={answer.isPending}
            onClick={() => send("deny")}
          >
            <XIcon className="size-4" />
            Deny
          </Button>
          <Button
            type="button"
            size="lg"
            className="h-11"
            disabled={answer.isPending}
            onClick={() => send("approve")}
          >
            {answer.isPending && answer.variables === "approve" ? (
              <Loader2Icon className="size-4 animate-spin" />
            ) : (
              <CheckIcon className="size-4" />
            )}
            Approve
          </Button>
        </div>
      </div>
    </LoginLayout>
  );
}

/**
 * The account the other device will get: approving signs it in as whoever is
 * signed in here, so show who that is and offer to switch first.
 */
function SigningInAs({ user, disabled }: { user: User; disabled: boolean }) {
  const { id } = Route.useParams();
  const navigate = useNavigate();
  const logout = useLogout();
  const name = user.display_name || user.username;
  return (
    <div className="flex flex-col gap-3 rounded-lg border px-4 py-3">
      <p className="text-muted-foreground text-xs">The other device will be signed in as</p>
      <div className="flex items-center gap-3">
        <span
          aria-hidden="true"
          className={`relative flex size-10 shrink-0 items-center justify-center overflow-hidden rounded-full font-medium text-sm text-white ${avatarColor(user.username)}`}
        >
          {initials(name)}
          {user.avatar_url && (
            <img src={user.avatar_url} alt="" className="absolute inset-0 size-full object-cover" />
          )}
        </span>
        <div className="flex min-w-0 flex-col">
          <span className="truncate font-medium">{name}</span>
          <span className="truncate text-muted-foreground text-sm">@{user.username}</span>
        </div>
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
              navigate({ to: "/login", search: { redirect: `/qr/${id}` }, replace: true });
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

function Detail({
  icon,
  label,
  children,
}: {
  icon: ReactNode;
  label: string;
  children: ReactNode;
}) {
  return (
    <div className="flex items-start gap-3">
      <span aria-hidden="true" className="mt-0.5 text-muted-foreground">
        {icon}
      </span>
      <div className="flex min-w-0 flex-col">
        <dt className="text-muted-foreground text-xs">{label}</dt>
        <dd className="break-words font-medium">{children}</dd>
      </div>
    </div>
  );
}

function Done() {
  return (
    <Button asChild variant="ghost" className="w-full">
      <Link to="/">Go to bedocu</Link>
    </Button>
  );
}
