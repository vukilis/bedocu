import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { RecoveryCodes, TotpSetup, TotpStatus } from "./types";

// Two-factor authentication (TOTP) of the signed-in user (v5.1.0), Settings → Security.

/** GET /me/totp: on or off, recovery codes left, and whether the server allows it. */
export function useMyTotp() {
  return useQuery({
    queryKey: queryKeys.myTotp,
    queryFn: ({ signal }) => api.get<TotpStatus>("me/totp", { signal }),
  });
}

/** After any change: the status and the activity log. */
function useTotpMutation<TVars, TData>(fn: (vars: TVars) => Promise<TData>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.myTotp }),
        qc.invalidateQueries({ queryKey: queryKeys.logsAll }),
      ]),
  });
}

/** Starts (or restarts) a setup: a new secret, its otpauth URI and QR code. */
export function useSetupTotp() {
  // Nothing to invalidate: setup changes nothing until it is confirmed.
  return useMutation({
    mutationFn: () => api.post<TotpSetup>("me/totp/setup"),
  });
}

/** Confirms the setup with a code from the app; answers the recovery codes (shown once). */
export function useEnableTotp() {
  return useTotpMutation((code: string) => api.post<RecoveryCodes>("me/totp/enable", { code }));
}

/** Turns two-factor off; `code` is a TOTP or a recovery code. */
export function useDisableTotp() {
  return useTotpMutation((code: string) => api.post<void>("me/totp/disable", { code }));
}

/** Replaces every recovery code; `code` is a current TOTP or recovery code. */
export function useRegenerateRecoveryCodes() {
  return useTotpMutation((code: string) =>
    api.post<RecoveryCodes>("me/totp/recovery-codes", { code }),
  );
}
