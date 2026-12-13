import { describe, expect, it } from "vitest";
import { checkAccent, contrastRatio } from "./contrast";

describe("contrastRatio", () => {
  it("is 21 for black on white and 1 for equal colours", () => {
    expect(contrastRatio("#000000", "#ffffff")).toBeCloseTo(21, 1);
    expect(contrastRatio("#123456", "#123456")).toBe(1);
  });
  it("is NaN for invalid input", () => {
    expect(contrastRatio("red", "#ffffff")).toBeNaN();
  });
});

describe("checkAccent", () => {
  it("blocks low text contrast and warns per background", () => {
    const c = checkAccent("#ffff00", "#ffffff");
    expect(c?.blocking).toBe(true);
    expect(c?.warnings).toContain("light");
    expect(checkAccent("#1d4ed8", "#ffffff")?.blocking).toBe(false);
  });
  it("returns null for an empty accent", () => {
    expect(checkAccent("", "#ffffff")).toBeNull();
  });
});
