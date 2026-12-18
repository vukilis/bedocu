// Pure helpers of the two-factor (TOTP) card in Settings → Security.

/** A base32 secret in groups of four for typing it by hand: "ABCD EFGH IJ". */
export function groupSecret(secret: string, size = 4): string {
  const clean = secret.replace(/\s+/g, "").toUpperCase();
  const groups: string[] = [];
  for (let i = 0; i < clean.length; i += size) groups.push(clean.slice(i, i + size));
  return groups.join(" ");
}

/** What the recovery-codes file names: whose codes, for which instance, from when. */
export interface RecoveryCodesContext {
  username: string;
  /** The instance's host (window.location.host). */
  host: string;
  /** When the codes were made (unix ms). */
  createdAt: number;
}

/** The downloadable .txt of recovery codes: a short header, then one code per line. */
export function recoveryCodesText(codes: readonly string[], ctx: RecoveryCodesContext): string {
  const date = new Date(ctx.createdAt).toISOString().slice(0, 10);
  return [
    `bedocu recovery codes for ${ctx.username} on ${ctx.host} (${date})`,
    "",
    "Each code signs you in once when you can't use your authenticator app.",
    "Keep them somewhere safe. Making new codes makes these stop working.",
    "",
    ...codes,
    "",
  ].join("\n");
}

/** The download's file name: bedocu-recovery-codes-<host>.txt (host made file-safe). */
export function recoveryCodesFileName(host: string): string {
  const safe = host.replace(/[^A-Za-z0-9.-]+/g, "-").replace(/^-+|-+$/g, "");
  return safe ? `bedocu-recovery-codes-${safe}.txt` : "bedocu-recovery-codes.txt";
}
