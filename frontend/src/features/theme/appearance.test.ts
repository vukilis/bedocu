import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  ACCENT_TEXT_VARS,
  ACCENT_VARS,
  APPEARANCE_KEY,
  applyAppearance,
  applyBranding,
  DEFAULT_BRAND_NAME,
  documentTitle,
  readCachedAppearance,
  toAppearance,
} from "./appearance";

// Minimal DOM and storage stand-ins (the test environment is node).
function fakeElement() {
  const attrs = new Map<string, string>();
  const style = new Map<string, string>();
  return {
    attrs,
    styles: style,
    rel: "",
    setAttribute: (k: string, v: string) => attrs.set(k, v),
    getAttribute: (k: string) => attrs.get(k) ?? null,
    removeAttribute: (k: string) => attrs.delete(k),
    style: {
      setProperty: (k: string, v: string) => style.set(k, v),
      removeProperty: (k: string) => style.delete(k),
    },
  };
}

let root: ReturnType<typeof fakeElement>;
let icon: ReturnType<typeof fakeElement>;
let store: Map<string, string>;

beforeEach(() => {
  root = fakeElement();
  icon = fakeElement();
  store = new Map();
  vi.stubGlobal("document", {
    documentElement: root,
    head: { appendChild: () => undefined },
    querySelector: () => icon,
    createElement: () => fakeElement(),
  });
  vi.stubGlobal("localStorage", {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => store.set(k, v),
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("applyAppearance", () => {
  it("sets the palette and accents, and caches them", () => {
    applyAppearance({ palette: "ocean", accent: "#1d4ed8", accentText: "#ffffff" });
    expect(root.attrs.get("data-palette")).toBe("ocean");
    for (const v of ACCENT_VARS) expect(root.styles.get(v)).toBe("#1d4ed8");
    for (const v of ACCENT_TEXT_VARS) expect(root.styles.get(v)).toBe("#ffffff");
    expect(readCachedAppearance()).toMatchObject({
      palette: "ocean",
      accent: "#1d4ed8",
      accentText: "#ffffff",
    });
  });

  it("removes the attribute for neutral and the overrides for empty or invalid accents", () => {
    applyAppearance({ palette: "rose", accent: "#1d4ed8", accentText: "#ffffff" });
    applyAppearance({ palette: "neutral", accent: "", accentText: "red" });
    expect(root.attrs.has("data-palette")).toBe(false);
    expect(root.styles.size).toBe(0);
    expect(readCachedAppearance()).toMatchObject({
      palette: "neutral",
      accent: "",
      accentText: "",
    });
  });

  it("keeps the cached branding", () => {
    applyBranding({ name: "Acme", logoUrl: "/api/v1/me/logo?v=1" });
    applyAppearance({ palette: "forest", accent: "", accentText: "" });
    expect(readCachedAppearance()).toMatchObject({
      palette: "forest",
      name: "Acme",
      logoUrl: "/api/v1/me/logo?v=1",
    });
  });

  it("never lets default colours replace cached personal ones", () => {
    applyAppearance({ palette: "ocean", accent: "", accentText: "" }, "default");
    expect(readCachedAppearance()).toMatchObject({ palette: "ocean", personal: false });

    applyAppearance({ palette: "rose", accent: "#1d4ed8", accentText: "" }, "user");
    expect(readCachedAppearance()).toMatchObject({ palette: "rose", personal: true });

    // Logged out (login or share page): shown, but the cache keeps the user's.
    applyAppearance({ palette: "neutral", accent: "", accentText: "" }, "default");
    expect(root.attrs.has("data-palette")).toBe(false);
    expect(readCachedAppearance()).toMatchObject({
      palette: "rose",
      accent: "#1d4ed8",
      personal: true,
    });
  });
});

describe("applyBranding", () => {
  it("points the favicon at the logo, else the built-in one", () => {
    applyBranding({ name: "Acme", logoUrl: "/api/v1/me/logo?v=2" });
    expect(icon.attrs.get("href")).toBe("/api/v1/me/logo?v=2");
    expect(icon.attrs.get("type")).toBe("image/png");
    applyBranding({ name: " ", logoUrl: null });
    expect(icon.attrs.get("href")).toBe("/favicon.svg");
    expect(icon.attrs.get("type")).toBe("image/svg+xml");
    expect(readCachedAppearance()).toMatchObject({ name: DEFAULT_BRAND_NAME, logoUrl: null });
  });
});

describe("readCachedAppearance", () => {
  it.each([
    ["nothing", undefined],
    ["garbage", "{"],
    ["wrong types", JSON.stringify({ palette: "pink", accent: "#FFF", name: 3, logoUrl: "" })],
  ])("falls back to defaults on %s", (_, raw) => {
    if (raw !== undefined) store.set(`bedocu:${APPEARANCE_KEY}`, raw);
    expect(readCachedAppearance()).toEqual({
      palette: "neutral",
      accent: "",
      accentText: "",
      name: DEFAULT_BRAND_NAME,
      logoUrl: null,
      personal: false,
    });
  });
});

describe("toAppearance", () => {
  it("normalizes API values", () => {
    expect(toAppearance({ color_theme: "violet", accent_color: "#aabbcc" })).toEqual({
      palette: "violet",
      accent: "#aabbcc",
      accentText: "",
    });
    expect(toAppearance({})).toEqual({ palette: "neutral", accent: "", accentText: "" });
  });
});

describe("documentTitle", () => {
  it.each([
    ["Acme", undefined, "Acme"],
    ["Acme", "Plan", "Plan · Acme"],
    ["  ", "Plan", "Plan · BeDocu"],
  ])("%s / %s -> %s", (ws, page, want) => {
    expect(documentTitle(ws, page)).toBe(want);
  });
});
