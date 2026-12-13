// Opens the search palette from outside the top nav (the `search` start view).
// The request is kept until SearchButton takes it, so it works whichever of
// the two mounts first.

const EVENT = "bedocu:open-search";
let pending = false;

/** Asks the top nav's search palette to open. */
export function requestOpenSearch(): void {
  pending = true;
  window.dispatchEvent(new Event(EVENT));
}

/** Takes a pending request (true once per request). */
export function takeOpenSearchRequest(): boolean {
  const p = pending;
  pending = false;
  return p;
}

/** Calls `open` for every request; returns the unsubscribe function. */
export function onOpenSearchRequest(open: () => void): () => void {
  const handler = () => {
    if (takeOpenSearchRequest()) open();
  };
  handler();
  window.addEventListener(EVENT, handler);
  return () => window.removeEventListener(EVENT, handler);
}
