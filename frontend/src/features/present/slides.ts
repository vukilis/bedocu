// Present (v8.0.0): a note cut into slides. A slide starts at every
// thematic break (`---`, `***`, `___`; the line itself is dropped) and at
// every h1/h2 heading (kept as the slide's title), outside code fences and
// only at the top level (not inside lists or quotes). Cuts come from
// markdown-it's token stream by their source line map, so a setext `---`
// under text is a heading, not a cut. A `---` directly before a heading
// leaves an empty slide between the two cuts, which is dropped: one cut.
import markdownit from "markdown-it";

let parser: ReturnType<typeof markdownit> | null = null;

/** The Markdown source of each slide, in order (empty slides dropped). */
export function splitSlides(src: string): string[] {
  parser ??= markdownit();
  const lines = src.split("\n");
  // [start, end) line ranges; a break's own lines belong to no slide.
  const cuts: { at: number; skip: number }[] = [];
  for (const t of parser.parse(src, {})) {
    if (t.level !== 0 || !t.map) continue;
    if (t.type === "hr") cuts.push({ at: t.map[0], skip: t.map[1] - t.map[0] });
    else if (t.type === "heading_open" && (t.tag === "h1" || t.tag === "h2")) {
      cuts.push({ at: t.map[0], skip: 0 });
    }
  }
  const slides: string[] = [];
  let start = 0;
  const push = (end: number) => {
    const text = lines.slice(start, end).join("\n").trim();
    if (text !== "") slides.push(text);
  };
  for (const c of cuts) {
    push(c.at);
    start = c.at + c.skip;
  }
  push(lines.length);
  return slides;
}

/** A slide index kept inside [0, count). */
export function clampSlide(i: number, count: number): number {
  if (count <= 0) return 0;
  return Math.min(Math.max(0, Math.trunc(i)), count - 1);
}

/**
 * How much bigger than the note text slides are: 1.6× on large screens, less
 * on tablets and phones (and on short landscape phones), so headings don't
 * break inside words and a slide fits more text.
 */
export function slideScale(width: number, height: number): number {
  let scale = width < 640 ? 1.05 : width < 1024 ? 1.3 : 1.6;
  if (height < 500) scale = Math.min(scale, 1.1);
  return scale;
}
