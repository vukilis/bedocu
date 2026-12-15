// "Continue with email" on the login page (decided 2026-12-13): one field,
// then the server picks Google, a 6-digit code (which may also create the
// account when sign-up is open) or nothing; a magic link stays a secondary
// action.
// Cold route: icons and primitives by subpath only (see login-layout.tsx).
import ArrowLeftIcon from "lucide-react/icons/arrow-left";
import ArrowRightIcon from "lucide-react/icons/arrow-right";
import LinkIcon from "lucide-react/icons/link";
import Loader2Icon from "lucide-react/icons/loader-circle";
import MailIcon from "lucide-react/icons/mail";
import MailCheckIcon from "lucide-react/icons/mail-check";
import { type FormEvent, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  normalizeCode,
  useEmailStart,
  useRequestEmailCode,
  useRequestMagicLink,
  useVerifyEmailCode,
} from "@/lib/api/auth";
import { FormAlert } from "./login-layout";
import { EMAIL_NOT_USABLE, signInErrorMessage } from "./sign-in-errors";

type Step = { kind: "email" } | { kind: "code"; email: string } | { kind: "link"; email: string };

const inputIcon =
  "pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground";

export function EmailSignIn({
  code,
  link,
  google,
  primary,
  onSignedIn,
}: {
  /** email_code is enabled. */
  code: boolean;
  /** magic_link is enabled. */
  link: boolean;
  /** google is enabled: "Continue" may hand the address to the Google sign-in. */
  google: ((loginHint: string) => void) | null;
  /** No password form above: the buttons are the main action and the field takes focus. */
  primary: boolean;
  onSignedIn: () => void;
}) {
  const [step, setStep] = useState<Step>({ kind: "email" });
  const [email, setEmail] = useState("");
  const [notUsable, setNotUsable] = useState(false);
  const emailStart = useEmailStart();
  const requestCode = useRequestEmailCode();
  const requestLink = useRequestMagicLink();
  const requestError = emailStart.error ?? requestCode.error ?? requestLink.error;
  const pending = emailStart.isPending || requestCode.isPending || requestLink.isPending;
  // "Continue" asks the server which way this address goes; with only magic
  // links there is nothing to ask, the link is the one action.
  const canContinue = code || google !== null;

  const reset = () => {
    emailStart.reset();
    requestCode.reset();
    requestLink.reset();
    setNotUsable(false);
  };

  function send(kind: "code" | "link", address: string) {
    reset();
    const onSuccess = () => setStep({ kind, email: address });
    if (kind === "code") requestCode.mutate(address, { onSuccess });
    else requestLink.mutate(address, { onSuccess });
  }

  function proceed(address: string) {
    reset();
    emailStart.mutate(address, {
      onSuccess: ({ next }) => {
        if (next === "google" && google) google(address);
        else if (next === "code" && code) send("code", address);
        else setNotUsable(true);
      },
    });
  }

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    // The clicked button says what to do; Enter in the field takes the first.
    const submitter = (e.nativeEvent as SubmitEvent).submitter;
    const action = submitter instanceof HTMLButtonElement ? submitter.value : "";
    const address = email.trim();
    if (action === "link" || !canContinue) send("link", address);
    else proceed(address);
  }

  const back = () => {
    reset();
    setStep({ kind: "email" });
  };

  if (step.kind === "code") {
    return (
      <CodeStep
        email={step.email}
        resend={() => send("code", step.email)}
        resending={requestCode.isPending}
        resendError={requestCode.error}
        onBack={back}
        onSignedIn={onSignedIn}
      />
    );
  }
  if (step.kind === "link") {
    return (
      <LinkSent
        email={step.email}
        resend={() => send("link", step.email)}
        resending={requestLink.isPending}
        resendError={requestLink.error}
        onBack={back}
      />
    );
  }

  const variant = primary ? "default" : "outline";
  return (
    <form className="flex flex-col gap-4" onSubmit={onSubmit}>
      <div className="flex flex-col gap-2">
        <Label htmlFor="email">Email</Label>
        <div className="relative">
          <MailIcon aria-hidden="true" className={inputIcon} />
          <Input
            id="email"
            name="email"
            type="email"
            autoComplete="email"
            autoCapitalize="none"
            spellCheck={false}
            required
            autoFocus={primary}
            value={email}
            onChange={(e) => {
              setEmail(e.target.value);
              setNotUsable(false);
            }}
            className="h-11 pl-9"
          />
        </div>
      </div>
      {notUsable && <FormAlert>{EMAIL_NOT_USABLE}</FormAlert>}
      {requestError && <FormAlert>{signInErrorMessage(requestError, "request")}</FormAlert>}
      <div className="flex flex-col gap-2">
        {canContinue && (
          <Button
            type="submit"
            value="continue"
            size="lg"
            variant={variant}
            className="h-11 w-full"
            disabled={pending}
          >
            {emailStart.isPending || requestCode.isPending ? (
              <Loader2Icon className="size-4 animate-spin" />
            ) : (
              <MailIcon className="size-4" />
            )}
            Continue with email
          </Button>
        )}
        {link && (
          <Button
            type="submit"
            value="link"
            size={canContinue ? "sm" : "lg"}
            variant={canContinue ? "link" : variant}
            className={canContinue ? "self-center" : "h-11 w-full"}
            disabled={pending}
          >
            {requestLink.isPending ? (
              <Loader2Icon className="size-4 animate-spin" />
            ) : (
              <LinkIcon className="size-4" />
            )}
            {canContinue ? "Email me a link instead" : "Email me a sign-in link"}
          </Button>
        )}
      </div>
    </form>
  );
}

function ResendRow({
  label,
  resend,
  resending,
  onBack,
}: {
  label: string;
  resend: () => void;
  resending: boolean;
  onBack: () => void;
}) {
  return (
    <div className="flex items-center justify-between gap-2 text-sm">
      <Button type="button" variant="ghost" size="sm" onClick={onBack}>
        <ArrowLeftIcon className="size-4" />
        Use another email
      </Button>
      <Button type="button" variant="link" size="sm" disabled={resending} onClick={resend}>
        {resending ? "Sending…" : label}
      </Button>
    </div>
  );
}

function CodeStep({
  email,
  resend,
  resending,
  resendError,
  onBack,
  onSignedIn,
}: {
  email: string;
  resend: () => void;
  resending: boolean;
  resendError: unknown;
  onBack: () => void;
  onSignedIn: () => void;
}) {
  const verify = useVerifyEmailCode();
  const [code, setCode] = useState("");

  const submit = (value: string) => {
    if (value.length !== 6 || verify.isPending) return;
    verify.mutate({ email, code: value }, { onSuccess: onSignedIn });
  };

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        submit(code);
      }}
    >
      <p className="text-muted-foreground text-sm">
        If this email can sign in here, we sent a code to{" "}
        <span className="break-all font-medium text-foreground">{email}</span>.
      </p>
      <div className="flex flex-col gap-2">
        <Label htmlFor="code">6-digit code</Label>
        <Input
          id="code"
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
            // A pasted or autofilled code signs in right away.
            if (next.length === 6 && next !== code) submit(next);
          }}
          className="h-11 text-center font-mono text-lg tracking-[0.5em]"
        />
      </div>
      {verify.isError && <FormAlert>{signInErrorMessage(verify.error, "code")}</FormAlert>}
      {!!resendError && <FormAlert>{signInErrorMessage(resendError, "request")}</FormAlert>}
      <Button
        type="submit"
        size="lg"
        className="group h-11 w-full"
        disabled={code.length !== 6 || verify.isPending}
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
      <ResendRow
        label="Send a new code"
        resend={() => {
          setCode("");
          verify.reset();
          resend();
        }}
        resending={resending}
        onBack={onBack}
      />
    </form>
  );
}

function LinkSent({
  email,
  resend,
  resending,
  resendError,
  onBack,
}: {
  email: string;
  resend: () => void;
  resending: boolean;
  resendError: unknown;
  onBack: () => void;
}) {
  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-start gap-3 rounded-lg border bg-muted/40 px-4 py-3 text-sm">
        <MailCheckIcon aria-hidden="true" className="mt-0.5 size-5 shrink-0 text-primary" />
        <div className="flex flex-col gap-1">
          <p className="font-medium">Check your email</p>
          <p className="text-muted-foreground">
            If an account with this verified email exists, we sent a sign-in link to{" "}
            <span className="break-all font-medium text-foreground">{email}</span>. It works once
            and expires soon.
          </p>
        </div>
      </div>
      {!!resendError && <FormAlert>{signInErrorMessage(resendError, "request")}</FormAlert>}
      <ResendRow label="Send a new link" resend={resend} resending={resending} onBack={onBack} />
    </div>
  );
}
