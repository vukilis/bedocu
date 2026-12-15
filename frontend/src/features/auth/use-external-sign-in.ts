// External sign-in from the login page (Google or an SSO provider): a popup
// that reports back over a BroadcastChannel (COOP same-origin severs
// window.opener), or a full-page redirect when the popup is blocked. No
// provider script runs on our pages.
import { useEffect, useRef, useState } from "react";
import {
  AUTH_CHANNEL,
  googleStartUrl,
  parseAuthMessage,
  rememberAuthProvider,
  ssoStartUrl,
  useAdoptSession,
} from "@/lib/api/auth";
import { externalSignInMessage } from "./sign-in-errors";

/** A provider to sign in with: its label and its start URL (popup or full page). */
export interface ExternalProvider {
  label: string;
  url: (popup: boolean) => string;
}

/** Google, optionally with the address preselected on its chooser. */
export function googleProvider(redirect: string, loginHint?: string): ExternalProvider {
  return {
    label: "Google",
    url: (popup) => googleStartUrl({ loginHint, redirect, popup }),
  };
}

/** A GUI-configured SSO provider (`sso:<id>`). */
export function ssoProvider(id: number, label: string, redirect: string): ExternalProvider {
  return { label, url: (popup) => ssoStartUrl(id, { redirect, popup }) };
}

export interface ExternalSignIn {
  /** Opens the popup (or redirects). Call it from a click/submit handler. */
  start: (provider: ExternalProvider) => void;
  /** The label of the provider whose popup is open, or null. */
  waiting: string | null;
  /** Stops waiting (and closes the popup if the browser still lets us). */
  cancel: () => void;
  /** The last failure, as a sentence. */
  error: string | null;
}

/**
 * Drives the sign-in popup. onSignedIn runs after a popup sign-in seeded the
 * session; a full-page sign-in goes to the redirect baked into the URL.
 */
export function useExternalSignIn(onSignedIn: () => void): ExternalSignIn {
  const adopt = useAdoptSession();
  const [waiting, setWaiting] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const popup = useRef<Window | null>(null);
  // The latest callbacks, so the channel listener needs no re-subscribe.
  const latest = useRef({ adopt, onSignedIn });
  latest.current = { adopt, onSignedIn };

  useEffect(() => {
    if (waiting === null || typeof BroadcastChannel === "undefined") return;
    const label = waiting;
    const channel = new BroadcastChannel(AUTH_CHANNEL);
    channel.onmessage = (e: MessageEvent) => {
      const msg = parseAuthMessage(e.data);
      if (!msg) return;
      popup.current = null;
      if (msg.status === "error") {
        setWaiting(null);
        setError(externalSignInMessage(msg.error, label));
        return;
      }
      latest.current
        .adopt()
        .then((user) => {
          setWaiting(null);
          if (user) latest.current.onSignedIn();
          else setError(externalSignInMessage(undefined, label));
        })
        .catch(() => {
          setWaiting(null);
          setError(externalSignInMessage(undefined, label));
        });
    };
    return () => channel.close();
  }, [waiting]);

  const start = (provider: ExternalProvider) => {
    setError(null);
    rememberAuthProvider(provider.label);
    const win =
      typeof BroadcastChannel === "undefined"
        ? null
        : window.open(provider.url(true), "bedocu-sign-in", "popup,width=500,height=650");
    if (!win) {
      // Blocked (or no BroadcastChannel to hear back on): do it in this tab.
      window.location.assign(provider.url(false));
      return;
    }
    popup.current = win;
    setWaiting(provider.label);
  };

  const cancel = () => {
    try {
      popup.current?.close();
    } catch {
      // COOP may refuse; the popup then just stays open.
    }
    popup.current = null;
    setWaiting(null);
  };

  return { start, waiting, cancel, error };
}
