import { describe, expect, it } from "vitest";
import { bundleAttachments, bundleText } from "./textbundle";

describe("textbundle", () => {
  const src = [
    "![a](../../_attachments/1-a.png)",
    "[doc](<../../_attachments/2-b.pdf#page=2>)",
    "[other](../plan.md) [web](https://example.com/x.png)",
    "```",
    "![in code](../../_attachments/1-a.png)",
    "```",
    "[ref]: ../../_attachments/3-c.txt",
  ].join("\n");

  it("lists the linked attachments outside code", () => {
    expect(bundleAttachments(src, "guide/api")).toEqual(["1-a.png", "2-b.pdf", "3-c.txt"]);
    expect(bundleAttachments("no links", "")).toEqual([]);
  });

  it("points the included attachments into assets/", () => {
    const out = bundleText(src, "guide/api", new Set(["1-a.png", "2-b.pdf"]));
    expect(out.split("\n")).toEqual([
      "![a](assets/1-a.png)",
      "[doc](<assets/2-b.pdf#page=2>)",
      "[other](../plan.md) [web](https://example.com/x.png)",
      "```",
      "![in code](../../_attachments/1-a.png)",
      "```",
      "[ref]: ../../_attachments/3-c.txt",
    ]);
  });

  it("resolves links from the project root", () => {
    expect(bundleText("![x](_attachments/x.png)", "", new Set(["x.png"]))).toBe(
      "![x](assets/x.png)",
    );
    // A wrong depth doesn't reach _attachments/.
    expect(bundleAttachments("![x](_attachments/x.png)", "guide")).toEqual([]);
  });
});
