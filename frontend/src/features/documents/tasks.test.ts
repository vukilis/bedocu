import { describe, expect, it } from "vitest";
import { taskProgress, toggleTaskLine } from "./tasks";

describe("toggleTaskLine", () => {
  it("checks and unchecks a bullet task", () => {
    const src = "# T\n\n- [ ] one\n- [x] two\n";
    expect(toggleTaskLine(src, 2)).toBe("# T\n\n- [x] one\n- [x] two\n");
    expect(toggleTaskLine(src, 3)).toBe("# T\n\n- [ ] one\n- [ ] two\n");
  });

  it("unchecks [X] and handles * + and ordered markers", () => {
    expect(toggleTaskLine("* [X] a", 0)).toBe("* [ ] a");
    expect(toggleTaskLine("+ [ ] a", 0)).toBe("+ [x] a");
    expect(toggleTaskLine("1. [ ] a", 0)).toBe("1. [x] a");
    expect(toggleTaskLine("12) [x] a", 0)).toBe("12) [ ] a");
  });

  it("toggles nested and quoted items, keeping the rest of the line", () => {
    const src = "- [ ] parent\n  - [ ] child `[ ]` text\n> - [x] quoted";
    expect(toggleTaskLine(src, 1)).toBe("- [ ] parent\n  - [x] child `[ ]` text\n> - [x] quoted");
    expect(toggleTaskLine(src, 2)).toBe("- [ ] parent\n  - [ ] child `[ ]` text\n> - [ ] quoted");
  });

  it("keeps CRLF line endings", () => {
    expect(toggleTaskLine("- [ ] a\r\n- [ ] b\r\n", 1)).toBe("- [ ] a\r\n- [x] b\r\n");
  });

  it("refuses non-task lines, fenced code and out-of-range lines", () => {
    const src = "text [ ] here\n- plain item\n```md\n- [ ] in code\n```\n- [ ]";
    expect(toggleTaskLine(src, 0)).toBeNull();
    expect(toggleTaskLine(src, 1)).toBeNull();
    expect(toggleTaskLine(src, 3)).toBeNull();
    expect(toggleTaskLine(src, 5)).toBeNull(); // no text: not rendered as a task
    expect(toggleTaskLine(src, 99)).toBeNull();
    expect(toggleTaskLine(src, -1)).toBeNull();
  });
});

describe("taskProgress", () => {
  it("counts done and total, skipping fenced code", () => {
    const src = [
      "- [x] a",
      "- [ ] b",
      "  - [X] nested",
      "~~~",
      "- [ ] code",
      "~~~",
      "````",
      "```",
      "- [x] still code",
      "````",
      "1. [ ] ordered",
      "- not a task",
    ].join("\n");
    expect(taskProgress(src)).toEqual({ done: 2, total: 4 });
  });

  it("is zero for a note without tasks", () => {
    expect(taskProgress("# Hi\n\ntext")).toEqual({ done: 0, total: 0 });
  });
});
