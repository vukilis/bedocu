// Tiny localStorage helpers. Storage can be unavailable (privacy modes,
// quota, disabled cookies), so every access is guarded and best-effort.

/** Prefix for every bedocu localStorage key. */
export const STORAGE_PREFIX = "bedocu:";

export function loadJSON(key: string): unknown {
  try {
    const raw = localStorage.getItem(STORAGE_PREFIX + key);
    return raw === null ? undefined : JSON.parse(raw);
  } catch {
    return undefined;
  }
}

export function saveJSON(key: string, value: unknown): void {
  try {
    localStorage.setItem(STORAGE_PREFIX + key, JSON.stringify(value));
  } catch {
    // Best effort: the UI still works, it just won't remember.
  }
}
