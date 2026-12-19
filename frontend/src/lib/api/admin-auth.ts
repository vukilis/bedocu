import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { MailTestResult, ProviderTestResult } from "./types";

// Admin → Authentication checks (v6.0.0): a connection test per SSO
// provider and a test mail to the signed-in admin.

/** Checks the provider's endpoints and client credentials; stores nothing. */
export function useTestSSOProvider() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.post<ProviderTestResult>(`admin/auth/providers/${id}/test`),
    // A test may explain an error status; refresh the list's statuses.
    onSettled: () => qc.invalidateQueries({ queryKey: queryKeys.adminSSOProviders }),
  });
}

/** Sends a test email to the signed-in admin's address and waits for SMTP. */
export function useSendTestMail() {
  return useMutation({
    mutationFn: () => api.post<MailTestResult>("admin/auth/mail/test"),
  });
}
