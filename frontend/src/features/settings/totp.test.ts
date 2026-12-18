import { describe, expect, it } from "vitest";
import { groupSecret, recoveryCodesFileName, recoveryCodesText } from "./totp";

describe("groupSecret", () => {
  it("groups in fours and upper-cases", () => {
    expect(groupSecret("abcdefghij")).toBe("ABCD EFGH IJ");
    expect(groupSecret("ABCDEFGH")).toBe("ABCD EFGH");
  });

  it("ignores spaces already in it", () => {
    expect(groupSecret("AB CD EF")).toBe("ABCD EF");
  });

  it("keeps an empty secret empty", () => {
    expect(groupSecret("")).toBe("");
  });
});

describe("recoveryCodesText", () => {
  it("has a header and one code per line", () => {
    const text = recoveryCodesText(["aaaaa-11111", "bbbbb-22222"], {
      username: "ana",
      host: "docs.example.com",
      createdAt: Date.UTC(2026, 11, 17, 10),
    });
    const lines = text.split("\n");
    expect(lines[0]).toBe("bedocu recovery codes for ana on docs.example.com (2026-12-17)");
    expect(lines).toContain("aaaaa-11111");
    expect(lines).toContain("bbbbb-22222");
    expect(text.endsWith("bbbbb-22222\n")).toBe(true);
  });
});

describe("recoveryCodesFileName", () => {
  it.each([
    ["docs.example.com", "bedocu-recovery-codes-docs.example.com.txt"],
    ["localhost:8080", "bedocu-recovery-codes-localhost-8080.txt"],
    ["", "bedocu-recovery-codes.txt"],
  ])("%s", (host, name) => {
    expect(recoveryCodesFileName(host)).toBe(name);
  });
});
