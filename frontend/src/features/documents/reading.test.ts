import { describe, expect, it } from "vitest";
import { editorTextSize, noteFont, noteWidth } from "./reading";

describe("reading preferences", () => {
  it("falls back to the defaults for unset or unknown values", () => {
    expect([noteWidth(undefined), noteWidth("huge"), noteWidth("wide")]).toEqual([
      "normal",
      "normal",
      "wide",
    ]);
    expect([noteFont(undefined), noteFont("comic"), noteFont("serif")]).toEqual([
      "sans",
      "sans",
      "serif",
    ]);
  });

  it("uses the note text size in the editor until it has its own", () => {
    expect(editorTextSize(undefined)).toBe(16);
    expect(editorTextSize({ editor_text_size: 0, note_text_size: 20 })).toBe(20);
    expect(editorTextSize({ editor_text_size: 13, note_text_size: 20 })).toBe(13);
  });
});
