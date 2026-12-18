// "Sign in with QR code" on the login page (v5.1.0): show a code, a device
// that is already signed in scans it and approves; this browser polls until
// then. Cold route: icons and primitives by subpath only (see login-layout.tsx).
import ArrowLeftIcon from "lucide-react/icons/arrow-left";
import CheckIcon from "lucide-react/icons/check";
import CopyIcon from "lucide-react/icons/copy";
import Loader2Icon from "lucide-react/icons/loader-circle";
import RefreshCwIcon from "lucide-react/icons/refresh-cw";
import SmartphoneIcon from "lucide-react/icons/smartphone";
import { useCallback, useEffect, useReducer, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { pollQrSignIn, useStartQrSignIn, useStartSession } from "@/lib/api/auth";
import { isApiError } from "@/lib/api/client";
import { FormAlert } from "./login-layout";
import { QrImage } from "./QrImage";
import { initialQrState, isPolling, QR_POLL_MS, qrReducer } from "./qr-state";
import { signInErrorMessage } from "./sign-in-errors";

export function QrSignIn({
  onSignedIn,
  onCancel,
}: {
  onSignedIn: () => void;
  onCancel: () => void;
}) {
  const [state, dispatch] = useReducer(qrReducer, initialQrState);
  const startQr = useStartQrSignIn();
  const startSession = useStartSession();
  const startMutate = startQr.mutate;

  const restart = useCallback(() => {
    dispatch({ type: "restart" });
    startMutate(undefined, {
      onSuccess: (code) => dispatch({ type: "started", code }),
      onError: (error) => dispatch({ type: "failed", error }),
    });
  }, [startMutate]);

  // One code per mount (Strict Mode runs effects twice in dev).
  const started = useRef(false);
  useEffect(() => {
    if (started.current) return;
    started.current = true;
    restart();
  }, [restart]);

  // The code on screen; a new one restarts the poll loop.
  const shown = isPolling(state) && state.phase === "waiting" ? state.code : null;

  // Poll every QR_POLL_MS while the code is shown and the tab is visible.
  useEffect(() => {
    if (!shown) return;
    const ctrl = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    let busy = false;

    const tick = async () => {
      timer = undefined;
      if (document.hidden) return; // visibilitychange resumes
      dispatch({ type: "tick", now: Date.now() });
      busy = true;
      try {
        const res = await pollQrSignIn(ctrl.signal);
        dispatch({ type: "polled", res, now: Date.now() });
      } catch (error) {
        if (ctrl.signal.aborted) return;
        // A dropped connection is retried; anything else ends the attempt.
        if (!(isApiError(error) && error.code === "network_error")) {
          dispatch({ type: "failed", error });
          return;
        }
      } finally {
        busy = false;
      }
      if (!ctrl.signal.aborted) timer = setTimeout(tick, QR_POLL_MS);
    };

    const onVisibility = () => {
      if (!document.hidden && timer === undefined && !busy) void tick();
    };
    document.addEventListener("visibilitychange", onVisibility);
    timer = setTimeout(tick, QR_POLL_MS);
    return () => {
      ctrl.abort();
      if (timer !== undefined) clearTimeout(timer);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [shown]);

  // Approved: the poll answer carries the user; start the session once.
  const approvedUser = state.phase === "approved" ? state.user : null;
  const signedIn = useRef(false);
  useEffect(() => {
    if (!approvedUser || signedIn.current) return;
    signedIn.current = true;
    startSession(approvedUser);
    onSignedIn();
  }, [approvedUser, startSession, onSignedIn]);

  return (
    <div className="flex flex-col gap-4">
      {state.phase === "starting" && (
        <p className="flex items-center gap-2 text-muted-foreground text-sm" aria-live="polite">
          <Loader2Icon aria-hidden="true" className="size-4 animate-spin" />
          Creating a sign-in code…
        </p>
      )}

      {state.phase === "waiting" && (
        <>
          <div className="flex flex-col items-center gap-3">
            <QrImage svg={state.code.qr_svg} alt="QR code to sign in to bedocu" />
            <p className="text-center text-muted-foreground text-sm" aria-live="polite">
              {state.scanned ? (
                <span className="inline-flex items-center gap-2 font-medium text-foreground">
                  <SmartphoneIcon aria-hidden="true" className="size-4 text-primary" />
                  Approve the sign-in on your device
                </span>
              ) : (
                "Scan with a phone or computer where you're already signed in to bedocu."
              )}
            </p>
          </div>
          <CopyLink url={state.code.url} />
        </>
      )}

      {state.phase === "approved" && (
        <p className="flex items-center gap-2 text-muted-foreground text-sm" aria-live="polite">
          <Loader2Icon aria-hidden="true" className="size-4 animate-spin" />
          Signing you in…
        </p>
      )}

      {state.phase === "denied" && (
        <>
          <FormAlert>The sign-in was denied on the other device.</FormAlert>
          <Button type="button" size="lg" className="h-11 w-full" onClick={restart}>
            <RefreshCwIcon className="size-4" />
            Try again
          </Button>
        </>
      )}

      {state.phase === "expired" && (
        <>
          <FormAlert>Code expired.</FormAlert>
          <Button type="button" size="lg" className="h-11 w-full" onClick={restart}>
            <RefreshCwIcon className="size-4" />
            Show a new code
          </Button>
        </>
      )}

      {state.phase === "error" && (
        <>
          <FormAlert>
            {state.error
              ? signInErrorMessage(state.error, "qr")
              : "Could not sign in with the QR code. Please try again."}
          </FormAlert>
          <Button type="button" size="lg" className="h-11 w-full" onClick={restart}>
            <RefreshCwIcon className="size-4" />
            Try again
          </Button>
        </>
      )}

      <Button type="button" variant="ghost" className="w-full" onClick={onCancel}>
        <ArrowLeftIcon className="size-4" />
        Other sign-in options
      </Button>
    </div>
  );
}

/** The approval link as text, for a device without a camera. */
function CopyLink({ url }: { url: string }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = setTimeout(() => setCopied(false), 1500);
    return () => clearTimeout(t);
  }, [copied]);
  return (
    <div className="flex flex-col gap-1">
      <p className="text-center text-muted-foreground text-xs">No camera? Open this link there:</p>
      <div className="flex items-center gap-1 rounded-md border bg-muted/40 py-1 pr-1 pl-3">
        <code className="min-w-0 flex-1 select-all truncate text-xs" title={url}>
          {url}
        </code>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="size-7"
          aria-label={copied ? "Copied" : "Copy link"}
          onClick={() => {
            void navigator.clipboard?.writeText(url).then(
              () => setCopied(true),
              () => {},
            );
          }}
        >
          {copied ? <CheckIcon className="size-3.5" /> : <CopyIcon className="size-3.5" />}
        </Button>
      </div>
    </div>
  );
}
