import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getPasskey, type RequestOptionsJSON } from "@/lib/webauthn";
import { api, isApiError } from "./client";
import { queryKeys } from "./keys";
import type {
  AuthMethods,
  AuthSessionResponse,
  LoginRequest,
  MagicLinkVerifyResponse,
  PasskeyOptionsResponse,
  QrPoll,
  QrRequest,
  QrStart,
  SignupRequest,
  TotpRequired,
  TotpVerifyRequest,
  User,
} from "./types";

/**
 * Fetches the current user. Resolves to null (not an error) when logged out.
 * Uses the session probe, which answers 200 with user null instead of a 401,
 * so a logged-out visit logs no failed request.
 */
export async function fetchMe(signal?: AbortSignal): Promise<User | null> {
  try {
    return (await api.get<AuthSessionResponse>("auth/session", { signal })).user;
  } catch (e) {
    if (isApiError(e) && e.status === 401) return null;
    throw e;
  }
}

export const meQueryOptions = queryOptions({
  queryKey: queryKeys.me,
  queryFn: ({ signal }) => fetchMe(signal),
  staleTime: 5 * 60_000,
});

/** The current user, or null when logged out. */
export function useMe() {
  return useQuery(meQueryOptions);
}

/** The sign-in methods the login page offers (no session needed). */
export const authMethodsQueryOptions = queryOptions({
  queryKey: queryKeys.authMethods,
  queryFn: ({ signal }) => api.get<AuthMethods>("auth/methods", { signal }),
  staleTime: 5 * 60_000,
});

/** The first factor passed, but the account has two-factor on: ask for a code next. */
export function isTotpRequired(v: unknown): v is TotpRequired {
  return (
    typeof v === "object" && v !== null && (v as { totp_required?: unknown }).totp_required === true
  );
}

/**
 * The user a sign-in answer carries: the User itself (password, email code)
 * or its `user` field (magic link, QR poll); null for anything else.
 */
export function sessionUser(res: unknown): User | null {
  if (typeof res !== "object" || res === null || isTotpRequired(res)) return null;
  if ("user" in res) {
    const u = (res as { user: unknown }).user;
    return typeof u === "object" && u !== null ? (u as User) : null;
  }
  return "id" in res && "username" in res ? (res as User) : null;
}

export function useLogin() {
  const start = useStartSession();
  return useMutation({
    mutationFn: (body: LoginRequest) => api.post<User | TotpRequired>("auth/login", body),
    onSuccess: (res) => {
      const user = sessionUser(res);
      if (user) start(user);
    },
  });
}

/**
 * The second step of a sign-in that answered totp_required: a TOTP or
 * recovery code. Answers what the first factor would have answered (a User,
 * or the magic link's answer), so callers continue as that factor does.
 */
export function useVerifyTotp<T = unknown>() {
  const start = useStartSession();
  return useMutation({
    mutationFn: (body: TotpVerifyRequest) => api.post<T>("auth/totp", body),
    onSuccess: (res) => {
      const user = sessionUser(res);
      if (user) start(user);
    },
  });
}

/** Starts a QR sign-in: the code to show and when it expires (binds a cookie). */
export function useStartQrSignIn() {
  return useMutation({
    mutationFn: () => api.post<QrStart>("auth/qr/start"),
  });
}

/** Asks whether the QR sign-in was approved; signs in once it is. */
export function pollQrSignIn(signal?: AbortSignal): Promise<QrPoll> {
  return api.post<QrPoll>("auth/qr/poll", undefined, { signal });
}

/** The approving device: who asks to be signed in (marks it scanned). */
export function fetchQrRequest(id: string, signal?: AbortSignal): Promise<QrRequest> {
  return api.get<QrRequest>(`auth/qr/${encodeURIComponent(id)}`, { signal });
}

/** The approving device approves or denies a QR sign-in. */
export function useAnswerQrRequest(id: string) {
  return useMutation({
    mutationFn: (answer: "approve" | "deny") =>
      api.post<void>(`auth/qr/${encodeURIComponent(id)}/${answer}`),
  });
}

/** Creates an account (self sign-up) and signs it in, like a login. */
export function useSignup() {
  const start = useStartSession();
  return useMutation({
    mutationFn: (body: SignupRequest) => api.post<User>("auth/signup", body),
    onSuccess: start,
  });
}

/** How a passkey sign-in asks the browser. */
export interface PasskeyLoginOptions {
  /** Wait for a passkey picked from the username field's autofill (conditional UI). */
  conditional?: boolean;
  /** Aborts the request (the conditional one, when the button starts a modal one). */
  signal?: AbortSignal;
}

/**
 * Signs in with a passkey: request options from the server, an assertion
 * from the browser, then the session. Rejects with PasskeyCancelled (see
 * isCancelError) when the user closes the dialog or the request is aborted.
 */
export function usePasskeyLogin() {
  const start = useStartSession();
  return useMutation({
    mutationFn: async ({ conditional, signal }: PasskeyLoginOptions = {}) => {
      const { options } = await api.post<PasskeyOptionsResponse<RequestOptionsJSON>>(
        "auth/passkey/start",
        undefined,
        { signal },
      );
      const credential = await getPasskey(options, { signal, conditional });
      return api.post<User>("auth/passkey/finish", { credential }, { signal });
    },
    onSuccess: start,
  });
}

/** After any sign-in: drop anything cached for a previous user, then seed /me. */
export function useStartSession() {
  const queryClient = useQueryClient();
  return (user: User) => {
    queryClient.clear();
    queryClient.setQueryData(queryKeys.me, user);
  };
}

/**
 * After a sign-in that happened outside this page (an SSO popup or
 * redirect): reads the new session from the probe and seeds it like a login.
 * Resolves to null when the probe finds no session.
 */
export function useAdoptSession() {
  const start = useStartSession();
  return async (): Promise<User | null> => {
    const user = await fetchMe();
    if (user) start(user);
    return user;
  };
}

/** Options of an SSO provider's start URL. */
export interface SSOStartOptions {
  /** Preselects the account on the provider's chooser (template google; others ignore it). */
  loginHint?: string;
  /** Where /login/done goes afterwards (passed through safeRedirect on the way back). */
  redirect?: string;
  /** The flow runs in a popup that reports back over BroadcastChannel. */
  popup?: boolean;
  /** Link the provider to the signed-in account instead of signing in. */
  link?: boolean;
}

/** GET /api/v1/auth/sso/{id}/start with its query (a navigation target, not a fetch). */
export function ssoStartUrl(id: number, opts: SSOStartOptions = {}): string {
  const qs = new URLSearchParams();
  if (opts.loginHint) qs.set("login_hint", opts.loginHint);
  if (opts.redirect) qs.set("redirect", opts.redirect);
  if (opts.popup) qs.set("popup", "1");
  if (opts.link) qs.set("link", "1");
  const q = qs.toString();
  return `/api/v1/auth/sso/${id}/start${q ? `?${q}` : ""}`;
}

/** The provider id of an `sso:<id>` method or identity, or null for anything else. */
export function ssoProviderId(methodId: string): number | null {
  const m = /^sso:([1-9][0-9]*)$/.exec(methodId);
  return m ? Number(m[1]) : null;
}

/** The channel the /login/done popup reports on (COOP severs window.opener). */
export const AUTH_CHANNEL = "bedocu-auth";

/** What /login/done posts on AUTH_CHANNEL. */
export interface AuthChannelMessage {
  status: "ok" | "error";
  error?: string;
}

/** A well-formed AuthChannelMessage, or null for anything else on the channel. */
export function parseAuthMessage(data: unknown): AuthChannelMessage | null {
  if (typeof data !== "object" || data === null) return null;
  const { status, error } = data as Record<string, unknown>;
  if (status !== "ok" && status !== "error") return null;
  return typeof error === "string" && error ? { status, error } : { status };
}

const PROVIDER_KEY = "bedocu:auth-provider";

/**
 * Remembers which provider (its label) an external sign-in or link was
 * started with, so the error that comes back through /login/done can name it.
 */
export function rememberAuthProvider(label: string): void {
  try {
    sessionStorage.setItem(PROVIDER_KEY, label);
  } catch {
    // Best effort.
  }
}

/** The label rememberAuthProvider stored last; "SSO" when there is none. */
export function lastAuthProvider(): string {
  try {
    return sessionStorage.getItem(PROVIDER_KEY) || "SSO";
  } catch {
    return "SSO";
  }
}

const LINK_ERROR_KEY = "bedocu:link-error";

/**
 * Keeps the error of a failed link (Settings → Link <provider>, full-page flow)
 * for the page /login/done returns to; sessionStorage, read once.
 */
export function stashLinkError(code: string): void {
  try {
    sessionStorage.setItem(LINK_ERROR_KEY, code);
  } catch {
    // Best effort.
  }
}

/** The stashed link error, removed as it is read ("" when there is none). */
export function takeLinkError(): string {
  try {
    const code = sessionStorage.getItem(LINK_ERROR_KEY) ?? "";
    sessionStorage.removeItem(LINK_ERROR_KEY);
    return code;
  } catch {
    return "";
  }
}

/**
 * Mails a 6-digit sign-in code. Always 204, whether or not the address
 * belongs to an account with a verified email. With sign-up open, a code to
 * an unused address creates the account when it is verified.
 */
export function useRequestEmailCode() {
  return useMutation({
    mutationFn: (email: string) => api.post<void>("auth/email-code", { email }),
  });
}

/** Signs in with a mailed code (401 invalid_code when wrong or expired). */
export function useVerifyEmailCode() {
  const start = useStartSession();
  return useMutation({
    mutationFn: (body: { email: string; code: string }) =>
      api.post<User | TotpRequired>("auth/email-code/verify", body),
    onSuccess: (res) => {
      const user = sessionUser(res);
      if (user) start(user);
    },
  });
}

/** Mails a one-time sign-in link (always 204, like the code). */
export function useRequestMagicLink() {
  return useMutation({
    mutationFn: (email: string) => api.post<void>("auth/magic-link", { email }),
  });
}

/**
 * Redeems a magic link. Opened in another browser than the one that asked for
 * it, the answer is confirm_required until it is posted again with confirm.
 */
export function useVerifyMagicLink() {
  const start = useStartSession();
  return useMutation({
    mutationFn: (body: { token: string; confirm: boolean }) =>
      api.post<MagicLinkVerifyResponse | TotpRequired>("auth/magic-link/verify", body),
    onSuccess: (res) => {
      const user = sessionUser(res);
      if (user) start(user);
    },
  });
}

/**
 * A recovery code as typed: letters and digits only, lower case, so
 * "ABCDE-12345", "abcde 12345" and "abcde12345" are the same code (the server
 * matches ignoring case, spaces and dashes too).
 */
export function normalizeRecoveryCode(input: string): string {
  return input.toLowerCase().replace(/[^a-z0-9]/g, "");
}

/** Digits only, at most 6: a pasted "123 456" or "Code: 123456" still works. */
export function normalizeCode(input: string): string {
  return input.replace(/\D/g, "").slice(0, 6);
}

/** The token of a magic link (`/login/magic#<token>`), or "" when there is none. */
export function magicLinkToken(hash: string): string {
  const token = hash.startsWith("#") ? hash.slice(1) : hash;
  return /^[A-Za-z0-9_-]+$/.test(token) ? token : "";
}

export function useLogout() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => api.post<void>("auth/logout"),
    // Even if the request fails (e.g. session already gone), forget the user locally.
    onSettled: () => {
      queryClient.clear();
      queryClient.setQueryData(queryKeys.me, null);
    },
  });
}

/**
 * Returns a same-origin path to go to after login. Anything that is not an
 * absolute path on this origin (e.g. "//evil.example", "https://...") falls
 * back to "/", so ?redirect= can't be used as an open redirect.
 */
export function safeRedirect(target: unknown): string {
  if (typeof target !== "string" || !target.startsWith("/") || target.startsWith("//")) return "/";
  if (target.includes("\\") || target.startsWith("/login") || target.startsWith("/signup"))
    return "/";
  return target;
}

const RETURN_TO_KEY = "bedocu:return-to";
const RETURN_TO_TTL = 60 * 60_000;

/**
 * Remembers where a sign-in should end when it leaves the login page: a
 * mailed link opens in a new tab, and a long target doesn't survive an SSO
 * provider. takeReturnTo reads it there.
 */
export function stashReturnTo(target: string): void {
  try {
    if (target === "/") localStorage.removeItem(RETURN_TO_KEY);
    else localStorage.setItem(RETURN_TO_KEY, JSON.stringify({ target, at: Date.now() }));
  } catch {
    // Storage off or full: the sign-in ends on Home.
  }
}

/** The stashed target, once; "/" without a recent one. */
export function takeReturnTo(): string {
  try {
    const raw = localStorage.getItem(RETURN_TO_KEY);
    localStorage.removeItem(RETURN_TO_KEY);
    const { target, at } = JSON.parse(raw ?? "{}") as { target?: unknown; at?: unknown };
    return typeof at === "number" && Math.abs(Date.now() - at) < RETURN_TO_TTL
      ? safeRedirect(target)
      : "/";
  } catch {
    return "/";
  }
}
