import { describe, expect, it } from "vitest";
import { generatePassword } from "./password";

describe("generatePassword", () => {
  it("has the requested length and only unambiguous characters", () => {
    for (const n of [12, 16, 32]) {
      const pw = generatePassword(n);
      expect(pw).toHaveLength(n);
      expect(pw).toMatch(/^[a-hjkmnp-zA-HJ-NP-Z2-9]+$/);
    }
  });

  it("is not constant", () => {
    expect(generatePassword()).not.toBe(generatePassword());
  });
});
