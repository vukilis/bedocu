import { describe, expect, it } from "vitest";
import { rebaseAttachmentLinks } from "./links";

// Same cases as TestRebaseAttachmentLinks in backend/internal/notes/links_test.go.
describe("rebaseAttachmentLinks", () => {
  it.each([
    [
      "root to nested",
      "![a](_attachments/1-a.png)",
      "",
      "api/v2",
      "![a](../../_attachments/1-a.png)",
    ],
    [
      "nested to root",
      "![a](../../_attachments/1-a.png)\n",
      "api/v2",
      "",
      "![a](_attachments/1-a.png)\n",
    ],
    [
      "angle brackets, title, fragment, ./",
      '![a](<./_attachments/1-a.png> "t") [b](_attachments/2-b.pdf#page=2)',
      "",
      "x",
      '![a](<../_attachments/1-a.png> "t") [b](../_attachments/2-b.pdf#page=2)',
    ],
    [
      "reference definition",
      '[img]: ../_attachments/1-a.png "t"',
      "x",
      "",
      '[img]: _attachments/1-a.png "t"',
    ],
    [
      "fenced code untouched",
      "```md\n![a](_attachments/1-a.png)\n```\n![b](_attachments/2-b.png)",
      "",
      "x",
      "```md\n![a](_attachments/1-a.png)\n```\n![b](../_attachments/2-b.png)",
    ],
    [
      "outside links untouched",
      "[a](../_attachments/1.png) [b](/_attachments/2.png) [c](https://x/_attachments/3.png) [d](_attachments/s/4.png)",
      "",
      "x",
      "[a](../_attachments/1.png) [b](/_attachments/2.png) [c](https://x/_attachments/3.png) [d](_attachments/s/4.png)",
    ],
  ])("%s", (_, input, from, to, want) => {
    expect(rebaseAttachmentLinks(input, from, to)).toBe(want);
  });
});
