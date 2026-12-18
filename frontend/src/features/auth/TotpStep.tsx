// The second sign-in step (v5.1.0): after password, email code or magic link
// answered totp_required, a 6-digit authenticator code or a recovery code.
// Cold route: icons and primitives by subpath only (see login-layout.tsx).
import ArrowLeftIcon from "lucide-react/icons/arrow-left";
import ArrowRightIcon from "lucide-react/icons/arrow-right";
import Loader2Icon from "lucide-react/icons/loader-circle";
import ShieldCheckIcon from "lucide-react/icons/shield-check";
import { type FormEvent, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { normalizeCode, normalizeRecoveryCode, useVerifyTotp } from "@/lib/api/auth";
import { isApiError } from "@/lib/api/client";
import { FormAlert } from "./login-layout";
import { signInErrorMessage } from "./sign-in-errors";

/** What the login pages show after the challenge lapsed (401 mfa_expired). */
export const MFA_EXPIRED_MESSAGE = "Your sign-in took too long. Please sign in again.";

function totpErrorMessage(error: unknown, recovery: boolean): string {
  if (isApiError(error) && error.code === "invalid_code") {
    return recovery
      ? "This recovery code is wrong or was already used."
      : "The code is wrong. Check your authenticator app and try again.";
  }
  return signInErrorMessage(error, "code");
}

export function TotpStep<T>({
  onSignedIn,
  onExpired,
  onCancel,
}: {
  /** Called with POST /auth/totp's answer (the first factor's usual body). */
  onSignedIn: (res: T) => void;
  /** The challenge is gone (expired or too many wrong codes): start over. */
  onExpired: () => void;
  onCancel: () => void;
}) {
  const verify = useVerifyTotp<T>();
  const [recovery, setRecovery] = useState(false);
  const [code, setCode] = useState("");

  const submit = (value: string) => {
    if (verify.isPending) return;
    if (recovery ? value.length === 0 : value.length !== 6) return;
    verify.mutate(recovery ? { recovery_code: value } : { code: value }, {
      onSuccess: onSignedIn,
      onError: (e) => {
        if (isApiError(e) && e.code === "mfa_expired") onExpired();
        else setCode("");
      },
    });
  };

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    submit(recovery ? normalizeRecoveryCode(code) : code);
  }

  const toggle = () => {
    setRecovery((r) => !r);
    setCode("");
    verify.reset();
  };

  const ready = recovery ? normalizeRecoveryCode(code).length > 0 : code.length === 6;

  return (
    <form className="flex flex-col gap-4" onSubmit={onSubmit}>
      <div className="flex items-start gap-3 rounded-lg border bg-muted/40 px-4 py-3 text-sm">
        <ShieldCheckIcon aria-hidden="true" className="mt-0.5 size-5 shrink-0 text-primary" />
        <p className="text-muted-foreground">
          {recovery
            ? "Enter one of the recovery codes you saved when you turned on two-factor authentication. Each code works once."
            : "Open your authenticator app and enter the 6-digit code for bedocu."}
        </p>
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor="totp-code">{recovery ? "Recovery code" : "Authentication code"}</Label>
        {recovery ? (
          <Input
            key="recovery"
            id="totp-code"
            name="recovery_code"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            placeholder="xxxxx-xxxxx"
            required
            autoFocus
            value={code}
            onChange={(e) => {
              setCode(e.target.value);
              verify.reset();
            }}
            className="h-11 text-center font-mono text-lg tracking-wider"
          />
        ) : (
          <Input
            key="totp"
            id="totp-code"
            name="code"
            inputMode="numeric"
            autoComplete="one-time-code"
            pattern="[0-9]{6}"
            placeholder="123456"
            required
            autoFocus
            value={code}
            onChange={(e) => {
              const next = normalizeCode(e.target.value);
              setCode(next);
              verify.reset();
              // A typed, pasted or autofilled code signs in right away.
              if (next.length === 6 && next !== code) submit(next);
            }}
            className="h-11 text-center font-mono text-lg tracking-[0.5em]"
          />
        )}
      </div>
      {verify.isError && <FormAlert>{totpErrorMessage(verify.error, recovery)}</FormAlert>}
      <Button
        type="submit"
        size="lg"
        className="group h-11 w-full"
        disabled={!ready || verify.isPending}
      >
        {verify.isPending ? (
          <>
            <Loader2Icon className="size-4 animate-spin" />
            Verifying…
          </>
        ) : (
          <>
            Verify
            <ArrowRightIcon className="size-4 transition-transform group-hover:translate-x-0.5" />
          </>
        )}
      </Button>
      <div className="flex items-center justify-between gap-2 text-sm">
        <Button type="button" variant="ghost" size="sm" onClick={onCancel}>
          <ArrowLeftIcon className="size-4" />
          Back
        </Button>
        <Button type="button" variant="link" size="sm" onClick={toggle}>
          {recovery ? "Use an authenticator code" : "Use a recovery code"}
        </Button>
      </div>
    </form>
  );
}
