import { useCallback, useSyncExternalStore } from "react";

/** Live result of a CSS media query (e.g. "(min-width: 48rem)"). */
export function useMediaQuery(query: string): boolean {
  const subscribe = useCallback(
    (onChange: () => void) => {
      const mql = window.matchMedia(query);
      mql.addEventListener("change", onChange);
      return () => mql.removeEventListener("change", onChange);
    },
    [query],
  );
  return useSyncExternalStore(subscribe, () => window.matchMedia(query).matches);
}

/** Tailwind's `md` breakpoint: the sidebar is inline at and above it, an overlay below. */
export const DESKTOP_QUERY = "(min-width: 48rem)";
