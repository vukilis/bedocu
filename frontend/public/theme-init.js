// Applies the cached theme before first paint, so a dark-mode user never sees
// a white flash while the app boots. It runs as a classic blocking
// <script src> in <head> (not inline), so the CSP needs no 'unsafe-inline'.
// Keep the key and values in sync with src/features/theme/theme.ts.
(() => {
  let theme;
  try {
    theme = JSON.parse(localStorage.getItem("bedocu:theme"));
  } catch {}
  if (theme !== "light" && theme !== "dark") {
    theme = matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  }
  if (theme === "dark") document.documentElement.classList.add("dark");
})();
