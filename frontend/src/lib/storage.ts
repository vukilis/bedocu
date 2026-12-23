// Tiny localStorage and sessionStorage helpers. Storage can be unavailable (privacy modes,
// quota, disabled cookies), so every access is guarded and best-effort.

/** Prefix for every bedocu storage key. */
export const STORAGE_PREFIX = "bedocu:";

function load(storage: () => Storage, key: string): unknown {
  try {
    const raw = storage().getItem(STORAGE_PREFIX + key);
    return raw === null ? undefined : JSON.parse(raw);
  } catch {
    return undefined;
  }
}

function save(storage: () => Storage, key: string, value: unknown): void {
  try {
    storage().setItem(STORAGE_PREFIX + key, JSON.stringify(value));
  } catch {
    // Best effort: the UI still works, it just won't remember.
  }
}

// Read inside the try: with storage blocked, even naming it throws.
const local = () => localStorage;
const session = () => sessionStorage;

export const loadJSON = (key: string) => load(local, key);
export const saveJSON = (key: string, value: unknown) => save(local, key, value);

/** Like loadJSON/saveJSON, but for this browser tab only (survives a reload). */
export const loadSessionJSON = (key: string) => load(session, key);
export const saveSessionJSON = (key: string, value: unknown) => save(session, key, value);
