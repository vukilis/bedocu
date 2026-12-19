import EyeIcon from "lucide-react/icons/eye";
import EyeOffIcon from "lucide-react/icons/eye-off";
import Loader2Icon from "lucide-react/icons/loader-circle";
import LockKeyholeIcon from "lucide-react/icons/lock-keyhole";
import { type FormEvent, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { FormAlert } from "./login-layout";

const inputIcon =
  "pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground";

/**
 * New password + confirmation on the sign-in pages (the forced change and
 * the invite page, v6.0.0); withCurrent adds the current password. A cold
 * route component: icons and primitives by subpath only (build/chunks.ts).
 */
export function NewPasswordForm({
  withCurrent = false,
  submitLabel,
  pending,
  error,
  onSubmit,
}: {
  withCurrent?: boolean;
  submitLabel: string;
  pending: boolean;
  /** The request's error message, or null. */
  error: string | null;
  onSubmit: (values: { current: string; password: string }) => void;
}) {
  const [show, setShow] = useState(false);
  const [mismatch, setMismatch] = useState(false);

  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    const password = String(form.get("password") ?? "");
    if (password !== String(form.get("confirm") ?? "")) {
      setMismatch(true);
      return;
    }
    setMismatch(false);
    onSubmit({ current: String(form.get("current") ?? ""), password });
  }

  return (
    <form className="flex flex-col gap-5" onSubmit={submit}>
      {withCurrent && (
        <div className="flex flex-col gap-2">
          <Label htmlFor="current">Current password</Label>
          <div className="relative">
            <LockKeyholeIcon aria-hidden="true" className={inputIcon} />
            <Input
              id="current"
              name="current"
              type="password"
              autoComplete="current-password"
              required
              autoFocus
              className="h-11 pl-9"
            />
          </div>
        </div>
      )}
      <div className="flex flex-col gap-2">
        <Label htmlFor="password">New password</Label>
        <div className="relative">
          <LockKeyholeIcon aria-hidden="true" className={inputIcon} />
          <Input
            id="password"
            name="password"
            type={show ? "text" : "password"}
            autoComplete="new-password"
            required
            autoFocus={!withCurrent}
            className="h-11 pr-10 pl-9"
          />
          <button
            type="button"
            onClick={() => setShow((v) => !v)}
            aria-label={show ? "Hide password" : "Show password"}
            aria-pressed={show}
            className="absolute top-1/2 right-1.5 flex size-8 -translate-y-1/2 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            {show ? <EyeOffIcon className="size-4" /> : <EyeIcon className="size-4" />}
          </button>
        </div>
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor="confirm">Confirm new password</Label>
        <div className="relative">
          <LockKeyholeIcon aria-hidden="true" className={inputIcon} />
          <Input
            id="confirm"
            name="confirm"
            type={show ? "text" : "password"}
            autoComplete="new-password"
            required
            aria-invalid={mismatch || undefined}
            onChange={() => setMismatch(false)}
            className="h-11 pl-9"
          />
        </div>
      </div>
      {mismatch && <FormAlert>The passwords don't match.</FormAlert>}
      {!mismatch && error && <FormAlert>{error}</FormAlert>}
      <Button type="submit" size="lg" className="mt-1 h-11 w-full" disabled={pending}>
        {pending ? <Loader2Icon className="size-4 animate-spin" /> : null}
        {submitLabel}
      </Button>
    </form>
  );
}
