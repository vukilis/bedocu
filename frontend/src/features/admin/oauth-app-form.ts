// Helpers of the OAuth app form (no React: tested on their own). The server
// checks everything again (oauthapps.checkRedirectURI).

/** The addresses in a text field, one per line. */
export function redirectUriLines(text: string): string[] {
  return [
    ...new Set(
      text
        .split("\n")
        .map((l) => l.trim())
        .filter(Boolean),
    ),
  ];
}

const LOOPBACK = ["localhost", "127.0.0.1", "[::1]"];

/** What is wrong with the first bad address, as a sentence; null = nothing. */
export function redirectUriProblem(lines: string[]): string | null {
  if (lines.length > 10) return "At most 10 redirect URIs.";
  for (const line of lines) {
    let url: URL;
    try {
      url = new URL(line);
    } catch {
      return `${line} is not a full address.`;
    }
    if (
      url.protocol !== "https:" &&
      !(url.protocol === "http:" && LOOPBACK.includes(url.hostname))
    ) {
      return `${line} must start with https:// (http:// only for localhost).`;
    }
    if (line.includes("#")) return `${line} can't have a #fragment.`;
    if (url.username || url.password) return `${line} can't contain a username or password.`;
  }
  return null;
}
