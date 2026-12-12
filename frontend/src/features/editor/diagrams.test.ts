import { describe, expect, it } from "vitest";
import {
  DiagramCache,
  diagramKey,
  errorLine,
  fenceSource,
  hasDiagrams,
  sourceHash,
} from "./diagrams";
import { createMarkdown, renderMarkdown } from "./markdown";

describe("hasDiagrams", () => {
  const md = createMarkdown();
  const env = { projectId: 1, dir: "" };

  it("finds mermaid figures in rendered markdown", () => {
    expect(hasDiagrams(renderMarkdown(md, "```mermaid\nflowchart LR\n A --> B\n```", env))).toBe(
      true,
    );
  });

  it("ignores other fences and text that mentions the attribute", () => {
    expect(hasDiagrams(renderMarkdown(md, "```js\nx\n```", env))).toBe(false);
    expect(hasDiagrams(renderMarkdown(md, 'text data-lang="mermaid" here', env))).toBe(false);
    expect(hasDiagrams(renderMarkdown(md, '`data-lang="mermaid"`', env))).toBe(false);
  });
});

describe("cache keys", () => {
  it("depend on source and font", () => {
    expect(diagramKey("a", "16px x")).toBe(diagramKey("a", "16px x"));
    expect(diagramKey("a", "16px x")).not.toBe(diagramKey("b", "16px x"));
    expect(diagramKey("a", "16px x")).not.toBe(diagramKey("a", "18px x"));
  });

  it("strip the fence's trailing newlines", () => {
    expect(fenceSource("graph TD\n A\n\n")).toBe("graph TD\n A");
  });

  it("hash sources stably", () => {
    expect(sourceHash("flowchart LR")).toBe(sourceHash("flowchart LR"));
    expect(sourceHash("flowchart LR")).not.toBe(sourceHash("flowchart RL"));
    expect(sourceHash("x")).toMatch(/^[0-9a-z]+$/);
  });
});

describe("DiagramCache", () => {
  it("misses for the same source at a new font size", () => {
    const c = new DiagramCache();
    c.set(diagramKey("graph TD", "16px Inter"), { svg: "16" });
    expect(c.get(diagramKey("graph TD", "18px Inter"))).toBeUndefined();
    expect(c.get(diagramKey("graph TD", "16px Inter"))).toEqual({ svg: "16" });
  });

  it("evicts the least recently used entry", () => {
    const c = new DiagramCache(2);
    c.set("a", { svg: "A" });
    c.set("b", { svg: "B" });
    expect(c.get("a")).toEqual({ svg: "A" }); // a is now the newest
    c.set("c", { error: "C" });
    expect(c.size).toBe(2);
    expect(c.get("b")).toBeUndefined();
    expect(c.get("a")).toEqual({ svg: "A" });
    expect(c.get("c")).toEqual({ error: "C" });
  });
});

describe("errorLine", () => {
  it("keeps the first and last line of a syntax error", () => {
    const err = new Error(
      "Parse error on line 2:\n A -->\n------^\nExpecting 'NODE_STRING', got 'EOF'",
    );
    expect(errorLine(err)).toBe(
      "Diagram error: Parse error on line 2: Expecting 'NODE_STRING', got 'EOF'",
    );
  });

  it("passes one-line errors and truncates long ones", () => {
    expect(errorLine(new Error("No diagram type detected."))).toBe(
      "Diagram error: No diagram type detected.",
    );
    expect(errorLine("x".repeat(500)).length).toBe(200);
  });
});
