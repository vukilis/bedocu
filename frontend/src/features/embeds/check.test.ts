import { describe, expect, it } from "vitest";
import { checkEmbed, enabledLabels } from "./check";
import * as rules from "./providers";

describe("checkEmbed", () => {
  const on = ["figma", "youtube"];

  it("names the providers that are on, in display order", () => {
    expect(enabledLabels(rules, on)).toBe("YouTube or Figma");
    expect(enabledLabels(rules, ["youtube", "vimeo", "loom"])).toBe("YouTube, Vimeo or Loom");
    expect(enabledLabels(rules, ["codepen", "unknown"])).toBe("CodePen");
  });

  it.each([
    ["https://youtu.be/M7lc1UVf-VE", /^$/],
    ["https://vimeo.com/76979871", /^Vimeo embeds are turned off here.*YouTube or Figma/],
    ["https://example.com/", /can be embedded.*YouTube or Figma/],
    ["https://www.youtube.com/@bedocu", /can be embedded/],
    ["http://youtu.be/M7lc1UVf-VE", /https:/],
    ["youtu.be/M7lc1UVf-VE", /https:/],
    ["", /https:/],
  ])("%s", (url, want) => {
    expect(checkEmbed(rules, url, on)).toMatch(want);
  });
});
