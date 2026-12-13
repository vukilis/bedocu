// Applies the cached theme before first paint, so a dark-mode user never sees
// a white flash while the app boots. It runs as a classic blocking
// <script src> in <head> (not inline), so the CSP needs no 'unsafe-inline'.
// Keep the keys and values in sync with src/features/theme/theme.ts (theme)
// and src/features/theme/appearance.ts (colour theme, accents, branding:
// APPEARANCE_KEY, ACCENT_VARS, ACCENT_TEXT_VARS, favicon) and the palette
// list with src/features/theme/palettes.ts.
(() => {
  const root = document.documentElement;
  let theme;
  try {
    theme = JSON.parse(localStorage.getItem("bedocu:theme"));
  } catch {}
  if (theme !== "light" && theme !== "dark") {
    theme = matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  }
  if (theme === "dark") root.classList.add("dark");

  let a;
  try {
    a = JSON.parse(localStorage.getItem("bedocu:appearance"));
  } catch {}
  if (!a || typeof a !== "object") return;
  const palettes = ["slate", "ocean", "forest", "rose", "amber", "violet"];
  if (palettes.includes(a.palette)) root.setAttribute("data-palette", a.palette);
  const hex = /^#[0-9a-f]{6}$/;
  if (hex.test(a.accent)) {
    for (const v of ["--primary", "--ring", "--sidebar-primary"])
      root.style.setProperty(v, a.accent);
  }
  if (hex.test(a.accentText)) {
    for (const v of ["--primary-foreground", "--sidebar-primary-foreground"]) {
      root.style.setProperty(v, a.accentText);
    }
  }
  if (typeof a.name === "string" && a.name.trim()) document.title = a.name;
  // Only a same-origin path (the server's /api/v1/branding/logo?v=...).
  if (typeof a.logoUrl === "string" && a.logoUrl.startsWith("/") && !a.logoUrl.startsWith("//")) {
    const link = document.querySelector('link[rel="icon"]');
    if (link) {
      link.setAttribute("href", a.logoUrl);
      link.setAttribute("type", "image/png");
    }
  }
})();
