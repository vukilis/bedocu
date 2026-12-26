import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { matchEmbed, PROVIDERS } from "../src/features/embeds/providers";

interface Fixtures {
  providers: { id: string; label: string; frame_sources: string[] }[];
  matches: { url: string; provider: string; src: string }[];
  refusals: { why: string; url: string }[];
}

// The file the Go tests read (internal/embeds) too: both sides must accept,
// build and refuse exactly the same. Read here and not imported in src/,
// because the image build type-checks the frontend without the backend.
const fixtures = JSON.parse(
  readFileSync(
    fileURLToPath(new URL("../../backend/internal/embeds/testdata/urls.json", import.meta.url)),
    "utf8",
  ),
) as Fixtures;

describe("embed providers (shared with Go)", () => {
  it("are the same, in the same order", () => {
    expect(PROVIDERS.map((p) => ({ id: p.id, label: p.label }))).toEqual(
      fixtures.providers.map((p) => ({ id: p.id, label: p.label })),
    );
  });

  it.each(fixtures.matches)("$url", ({ url, provider, src }) => {
    const m = matchEmbed(url);
    expect(m && { id: m.id, src: m.src }).toEqual({ id: provider, src });
    // The CSP allows the framed address, and it can't leave an attribute.
    const sources = fixtures.providers.find((p) => p.id === provider)?.frame_sources ?? [];
    expect(sources.some((s) => src.startsWith(s))).toBe(true);
    expect(m?.src).toMatch(/^https:\/\/[A-Za-z0-9%_.~!*'()+/=?&#-]+$/);
  });

  it.each(fixtures.refusals)("refuses: $why", ({ url }) => {
    expect(matchEmbed(url)).toBeNull();
  });
});
