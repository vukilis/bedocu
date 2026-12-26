import { resourceLabel } from "@/features/settings/api-keys";

// What the OAuth consent page shows (no React: tested on its own).

/** Where the user goes after answering: the host, and whether it is this device. */
export function redirectTarget(uri: string): { host: string; local: boolean } {
  try {
    const u = new URL(uri);
    return {
      host: u.host,
      local: ["localhost", "127.0.0.1", "[::1]"].includes(u.hostname),
    };
  } catch {
    return { host: uri, local: false };
  }
}

/** Only web addresses may be opened, whatever the server says. */
export function isWebUrl(url: string): boolean {
  return /^https?:\/\//i.test(url);
}

export interface ScopeLine {
  scope: string;
  label: string;
  hint: string;
  /** It may also change things. */
  write: boolean;
  /** Not allowed earlier, while other access was. */
  added: boolean;
}

/** The access an app asks for in plain words; what it didn't have before is marked. */
export function scopeLines(scopes: string[], granted: string[]): ScopeLine[] {
  return scopes.map((scope) => {
    const [resource = "", access] = scope.split(":");
    const write = access === "write";
    const had = granted.includes(scope) || (!write && granted.includes(`${resource}:write`));
    return {
      scope,
      ...resourceLabel(resource),
      write,
      added: granted.length > 0 && !had,
    };
  });
}
