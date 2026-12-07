import { describe, expect, it } from "vitest";
import { chunkGroupName, type GraphContext, type ModuleGraphInfo } from "./chunks";

/** A fake module graph: id → static importers ("*" marks the entry). */
function graph(edges: Record<string, string[]>): GraphContext {
  return {
    getModuleInfo(id): ModuleGraphInfo | null {
      const importers = edges[id];
      if (!importers) return null;
      return { isEntry: importers.includes("*"), importers: importers.filter((i) => i !== "*") };
    },
  };
}

const NM = "/app/node_modules";
const ctx = () =>
  graph({
    "/app/src/main.tsx": ["*"],
    "/app/src/routes/__root.tsx": ["/app/src/main.tsx"],
    "/app/src/components/ui/sonner.tsx": ["/app/src/routes/__root.tsx"],
    [`${NM}/lucide-react/dist/esm/icons/info.mjs`]: [
      "/app/src/components/ui/sonner.tsx",
      `${NM}/lucide-react/dist/esm/lucide-react.mjs`,
    ],
    [`${NM}/lucide-react/dist/esm/lucide-react.mjs`]: [
      "/app/src/routes/_app.tsx?tsr-split=component",
      "/app/src/routes/login.tsx?tsr-split=component",
    ],
    [`${NM}/lucide-react/dist/esm/icons/plus.mjs`]: [
      `${NM}/lucide-react/dist/esm/lucide-react.mjs`,
    ],
    "/app/src/routes/_app.tsx?tsr-split=component": [],
    "/app/src/routes/login.tsx?tsr-split=component": [],
    "/app/src/components/ui/dialog.tsx": ["/app/src/routes/_app.tsx?tsr-split=component"],
    "/app/src/components/ui/label.tsx": [
      "/app/src/routes/login.tsx?tsr-split=component",
      "/app/src/routes/_app.tsx?tsr-split=component",
    ],
    [`${NM}/radix-ui/dist/label.mjs`]: ["/app/src/components/ui/label.tsx"],
    "/app/src/features/editor/Preview.tsx": ["/app/src/routes/_app.tsx?tsr-split=component"],
  });

describe("chunkGroupName", () => {
  it.each([
    ["/app/src/routes/__root.tsx", "entry"],
    // Imported by the entry directly; the barrel path does not count.
    [`${NM}/lucide-react/dist/esm/icons/info.mjs`, "entry"],
    // Only reachable through the barrel: grouped although login imports the barrel.
    [`${NM}/lucide-react/dist/esm/icons/plus.mjs`, "icons"],
    ["/app/src/components/ui/dialog.tsx", "ui"],
    // Used by the login page: left to automatic chunking.
    ["/app/src/components/ui/label.tsx", null],
    [`${NM}/radix-ui/dist/label.mjs`, null],
    // Feature code is not grouped.
    ["/app/src/features/editor/Preview.tsx", null],
    ["/app/unknown.ts", null],
  ])("%s → %s", (id, want) => {
    expect(chunkGroupName(id, ctx())).toBe(want);
  });

  it("handles import cycles", () => {
    const c = graph({
      "/app/src/lib/a.ts": ["/app/src/lib/b.ts"],
      "/app/src/lib/b.ts": ["/app/src/lib/a.ts", "/app/src/routes/_app.tsx?tsr-split=component"],
      "/app/src/routes/_app.tsx?tsr-split=component": [],
    });
    expect(chunkGroupName("/app/src/lib/a.ts", c)).toBe("ui");
  });
});
