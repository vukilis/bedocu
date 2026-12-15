// Passkey sign-in on the login page: a conditional request (passkey autofill
// in the username field) that waits in the background, and a modal one from
// the button, which aborts the conditional one first.
import { useEffect, useRef, useState } from "react";
import { usePasskeyLogin } from "@/lib/api/auth";
import { isCancelError, isConditionalAvailable } from "@/lib/webauthn";

export interface PasskeySignIn {
  /** Starts the modal request (the "Sign in with a passkey" button). */
  start: () => void;
  /** The modal request is running. */
  pending: boolean;
  /** The last failure worth showing (never a cancel), or null. */
  error: unknown;
}

/**
 * `conditional`: also offer passkeys in the autofill of a field with
 * autocomplete="username webauthn", while the page is open.
 */
export function usePasskeySignIn(onSignedIn: () => void, conditional: boolean): PasskeySignIn {
  const modal = usePasskeyLogin();
  const auto = usePasskeyLogin();
  const autoMutate = auto.mutate;
  const signedIn = useRef(onSignedIn);
  signedIn.current = onSignedIn;
  const controller = useRef<AbortController | null>(null);
  // Bumped after a modal request that didn't sign in, to listen for autofill
  // again (only then: a failing conditional request must not loop).
  const [round, setRound] = useState(0);
  // Kept here, not in the mutations: restarting the conditional request resets them.
  const [error, setError] = useState<unknown>(null);

  // biome-ignore lint/correctness/useExhaustiveDependencies: round restarts the request after a modal one.
  useEffect(() => {
    if (!conditional) return;
    const ac = new AbortController();
    controller.current = ac;
    void isConditionalAvailable().then((ok) => {
      if (!ok || ac.signal.aborted) return;
      autoMutate(
        { conditional: true, signal: ac.signal },
        {
          onSuccess: () => signedIn.current(),
          onError: (e) => {
            // An aborted request is replaced by its successor: nothing to do.
            if (!ac.signal.aborted && !isCancelError(e)) setError(e);
          },
        },
      );
    });
    return () => ac.abort();
  }, [conditional, autoMutate, round]);

  const start = () => {
    controller.current?.abort();
    setError(null);
    modal.mutate(
      {},
      {
        onSuccess: () => signedIn.current(),
        onError: (e) => {
          if (!isCancelError(e)) setError(e);
          setRound((r) => r + 1);
        },
      },
    );
  };

  return { start, pending: modal.isPending, error };
}
