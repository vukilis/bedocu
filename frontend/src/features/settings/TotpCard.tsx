// Settings → Security → Two-factor authentication (v5.1.0): set up TOTP with
// an authenticator app, see and regenerate recovery codes, turn it off.
import {
  CheckIcon,
  CopyIcon,
  DownloadIcon,
  ShieldCheckIcon,
  ShieldOffIcon,
  TriangleAlertIcon,
} from "lucide-react";
import { type FormEvent, useEffect, useId, useRef, useState } from "react";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { QrImage } from "@/features/auth/QrImage";
import { normalizeCode, useMe } from "@/lib/api/auth";
import { usePreferences } from "@/lib/api/preferences";
import {
  useDisableTotp,
  useEnableTotp,
  useMyTotp,
  useRegenerateRecoveryCodes,
  useSetupTotp,
} from "@/lib/api/totp";
import { formatDate } from "@/lib/datetime";
import { FormError } from "./FormError";
import { groupSecret, recoveryCodesFileName, recoveryCodesText } from "./totp";

/** The card's id, for the Sign-in methods overview's jump. */
export const TOTP_CARD_ID = "security-totp";

type Prompt = "regenerate" | "disable" | null;

export function TotpCard() {
  const totp = useMyTotp();
  const fmt = usePreferences().data?.date_format ?? "DD.MM.YYYY";
  const [setupOpen, setSetupOpen] = useState(false);
  const [prompt, setPrompt] = useState<Prompt>(null);
  const s = totp.data;

  return (
    <Card id={TOTP_CARD_ID} className="scroll-mt-4">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          Two-factor authentication
          {s?.enabled && <Badge variant="secondary">On</Badge>}
        </CardTitle>
        <CardDescription>
          After your password, email code or email link, also ask for a code from an authenticator
          app (Aegis, 2FAS, Google Authenticator, 1Password, …). Passkeys, single sign-on and QR
          sign-in don't ask for it.
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-2 text-sm">
        {totp.isError ? (
          <p className="text-muted-foreground">Could not load the two-factor settings.</p>
        ) : !s ? null : s.enabled ? (
          <>
            <p className="flex items-center gap-2">
              <ShieldCheckIcon aria-hidden="true" className="size-4 text-emerald-600" />
              Turned on{s.enabled_at ? ` ${formatDate(s.enabled_at, fmt)}` : ""}.
            </p>
            <p
              className={
                s.recovery_codes_left <= 2
                  ? "text-amber-600 dark:text-amber-500"
                  : "text-muted-foreground"
              }
            >
              {s.recovery_codes_left === 1
                ? "1 recovery code left."
                : `${s.recovery_codes_left} recovery codes left.`}
              {s.recovery_codes_left <= 2 && " Make new ones so you don't get locked out."}
            </p>
          </>
        ) : s.available ? (
          <p className="text-muted-foreground">Off.</p>
        ) : (
          <p className="text-muted-foreground">
            Not available: the administrator must set <code>BEDOCU_SECRET_KEY</code>.
          </p>
        )}
      </CardContent>
      {s && (
        <CardFooter className="flex flex-wrap justify-end gap-2">
          {s.enabled ? (
            <>
              <Button type="button" variant="outline" onClick={() => setPrompt("regenerate")}>
                Regenerate recovery codes
              </Button>
              <Button type="button" variant="destructive" onClick={() => setPrompt("disable")}>
                <ShieldOffIcon aria-hidden="true" />
                Turn off
              </Button>
            </>
          ) : (
            <Button type="button" disabled={!s.available} onClick={() => setSetupOpen(true)}>
              <ShieldCheckIcon aria-hidden="true" />
              Set up
            </Button>
          )}
        </CardFooter>
      )}
      {setupOpen && <SetupDialog onClose={() => setSetupOpen(false)} />}
      {prompt && <CodePromptDialog kind={prompt} onClose={() => setPrompt(null)} />}
    </Card>
  );
}

/** Set up: scan the QR code (or type the key), confirm a code, save the recovery codes. */
function SetupDialog({ onClose }: { onClose: () => void }) {
  const id = useId();
  const setup = useSetupTotp();
  const enable = useEnableTotp();
  const [code, setCode] = useState("");
  const [codes, setCodes] = useState<string[] | null>(null);
  const startSetup = setup.mutate;

  // A fresh secret each time the dialog opens (replaces an unconfirmed one);
  // once per mount, also under Strict Mode.
  const started = useRef(false);
  useEffect(() => {
    if (started.current) return;
    started.current = true;
    startSetup();
  }, [startSetup]);

  const confirm = (value: string) => {
    if (value.length !== 6 || enable.isPending) return;
    enable.mutate(value, {
      onSuccess: (res) => {
        setCodes(res.recovery_codes);
        toast.success("Two-factor authentication is on");
      },
      onError: () => setCode(""),
    });
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    confirm(code);
  };

  const data = setup.data;
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        // Recovery codes are shown once: no closing by a stray click outside.
        onInteractOutside={(e) => codes && e.preventDefault()}
        className="sm:max-w-md"
      >
        {codes ? (
          <>
            <DialogHeader>
              <DialogTitle>Save your recovery codes</DialogTitle>
              <DialogDescription>
                Each code signs you in once when you can't use your authenticator app. They are
                shown only now.
              </DialogDescription>
            </DialogHeader>
            <RecoveryCodesList codes={codes} />
            <DialogFooter>
              <Button type="button" onClick={onClose}>
                I've saved them
              </Button>
            </DialogFooter>
          </>
        ) : (
          <form onSubmit={submit} className="flex flex-col gap-4">
            <DialogHeader>
              <DialogTitle>Set up two-factor authentication</DialogTitle>
              <DialogDescription>
                Scan the QR code with your authenticator app, then enter the 6-digit code it shows.
              </DialogDescription>
            </DialogHeader>
            {setup.isError ? (
              <FormError error={setup.error} fallback="Could not start the setup." />
            ) : !data ? (
              <p className="text-muted-foreground text-sm">Creating a key…</p>
            ) : (
              <>
                <div className="flex justify-center">
                  <QrImage svg={data.qr_svg} alt="QR code for your authenticator app" />
                </div>
                <ManualKey secret={data.secret} />
                <div className="flex flex-col gap-2">
                  <Label htmlFor={`${id}-code`}>Code from the app</Label>
                  <Input
                    id={`${id}-code`}
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    pattern="[0-9]{6}"
                    placeholder="123456"
                    autoFocus
                    value={code}
                    onChange={(e) => {
                      const next = normalizeCode(e.target.value);
                      setCode(next);
                      enable.reset();
                      if (next.length === 6 && next !== code) confirm(next);
                    }}
                    className="text-center font-mono text-lg tracking-[0.5em]"
                  />
                </div>
                <FormError error={enable.error} fallback="Could not turn on two-factor." />
              </>
            )}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>
                Cancel
              </Button>
              <Button type="submit" disabled={!data || code.length !== 6 || enable.isPending}>
                {enable.isPending ? "Checking…" : "Turn on"}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

/** The secret for apps that can't scan: grouped in fours, with a copy button. */
function ManualKey({ secret }: { secret: string }) {
  return (
    <div className="flex flex-col gap-1.5">
      <p className="text-muted-foreground text-xs">Can't scan it? Enter this key in the app:</p>
      <div className="flex items-center gap-1 rounded-md border bg-muted/40 py-1 pr-1 pl-3">
        <code className="min-w-0 flex-1 select-all break-all font-mono text-sm">
          {groupSecret(secret)}
        </code>
        <CopyButton text={secret} label="Copy key" />
      </div>
    </div>
  );
}

function CopyButton({ text, label }: { text: string; label: string }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = setTimeout(() => setCopied(false), 1500);
    return () => clearTimeout(t);
  }, [copied]);
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      className="size-8"
      aria-label={copied ? "Copied" : label}
      title={label}
      onClick={() => {
        void navigator.clipboard?.writeText(text).then(
          () => setCopied(true),
          () => toast.error("Could not copy"),
        );
      }}
    >
      {copied ? <CheckIcon /> : <CopyIcon />}
    </Button>
  );
}

/** Recovery codes, shown once: copy them all or download a .txt. */
function RecoveryCodesList({ codes }: { codes: string[] }) {
  const username = useMe().data?.username ?? "";
  const [createdAt] = useState(() => Date.now());
  const host = window.location.host;
  const text = recoveryCodesText(codes, { username, host, createdAt });

  const download = () => {
    const url = URL.createObjectURL(new Blob([text], { type: "text/plain;charset=utf-8" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = recoveryCodesFileName(host);
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 0);
  };

  return (
    <div className="flex flex-col gap-3">
      <ul className="grid grid-cols-2 gap-x-6 gap-y-1.5 rounded-md border bg-muted/40 px-4 py-3 font-mono text-sm">
        {codes.map((c) => (
          <li key={c} className="select-all">
            {c}
          </li>
        ))}
      </ul>
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            void navigator.clipboard?.writeText(codes.join("\n")).then(
              () => toast.success("Recovery codes copied"),
              () => toast.error("Could not copy"),
            );
          }}
        >
          <CopyIcon aria-hidden="true" />
          Copy all
        </Button>
        <Button type="button" variant="outline" size="sm" onClick={download}>
          <DownloadIcon aria-hidden="true" />
          Download .txt
        </Button>
      </div>
    </div>
  );
}

/**
 * Asks for a current code before regenerating recovery codes or turning
 * two-factor off; either accepts a TOTP or a recovery code.
 */
function CodePromptDialog({
  kind,
  onClose,
}: {
  kind: "regenerate" | "disable";
  onClose: () => void;
}) {
  const id = useId();
  const disable = useDisableTotp();
  const regenerate = useRegenerateRecoveryCodes();
  const [code, setCode] = useState("");
  const [codes, setCodes] = useState<string[] | null>(null);
  const m = kind === "disable" ? disable : regenerate;
  const value = code.trim();

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!value || m.isPending) return;
    if (kind === "disable") {
      disable.mutate(value, {
        onSuccess: () => {
          toast.success("Two-factor authentication is off");
          onClose();
        },
      });
    } else {
      regenerate.mutate(value, { onSuccess: (res) => setCodes(res.recovery_codes) });
    }
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent onInteractOutside={(e) => codes && e.preventDefault()} className="sm:max-w-md">
        {codes ? (
          <>
            <DialogHeader>
              <DialogTitle>New recovery codes</DialogTitle>
              <DialogDescription>
                Your old recovery codes no longer work. These are shown only now.
              </DialogDescription>
            </DialogHeader>
            <RecoveryCodesList codes={codes} />
            <DialogFooter>
              <Button type="button" onClick={onClose}>
                I've saved them
              </Button>
            </DialogFooter>
          </>
        ) : (
          <form onSubmit={submit} className="flex flex-col gap-4">
            <DialogHeader>
              <DialogTitle>
                {kind === "disable"
                  ? "Turn off two-factor authentication?"
                  : "Regenerate recovery codes?"}
              </DialogTitle>
              <DialogDescription>
                {kind === "disable"
                  ? "Sign-in will no longer ask for a code from your app. Your recovery codes stop working."
                  : "Every current recovery code stops working and you get ten new ones."}
              </DialogDescription>
            </DialogHeader>
            {kind === "disable" && (
              <p className="flex items-start gap-2 text-amber-600 text-sm dark:text-amber-500">
                <TriangleAlertIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
                Your account will be protected by one factor only.
              </p>
            )}
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-code`}>Authentication code or recovery code</Label>
              <Input
                id={`${id}-code`}
                autoComplete="one-time-code"
                autoCapitalize="none"
                spellCheck={false}
                autoFocus
                value={code}
                onChange={(e) => {
                  setCode(e.target.value);
                  m.reset();
                }}
                className="font-mono"
              />
            </div>
            <FormError
              error={m.error}
              fallback={
                kind === "disable"
                  ? "Could not turn off two-factor."
                  : "Could not make new recovery codes."
              }
            />
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>
                Cancel
              </Button>
              <Button
                type="submit"
                variant={kind === "disable" ? "destructive" : "default"}
                disabled={!value || m.isPending}
              >
                {m.isPending ? "Checking…" : kind === "disable" ? "Turn off" : "Regenerate"}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
