import { describe, expect, it } from "vitest";
import { EMBED_HELP } from "./help";
import { matchEmbed, PROVIDERS } from "./providers";

describe("EMBED_HELP", () => {
  it("has an example that works for every provider", () => {
    expect(Object.keys(EMBED_HELP)).toEqual(PROVIDERS.map((p) => p.id));
    for (const [id, h] of Object.entries(EMBED_HELP)) {
      expect(matchEmbed(h.example)?.id, h.example).toBe(id);
    }
  });
});
