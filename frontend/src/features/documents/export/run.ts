// Export actions of the ExportMenu, loaded on the first click (dynamic
// import), so the read view's chunk doesn't carry them. Client only: no
// request besides reading the note's attachments and images.
import { type ExportNote, exportMain, renderHtmlFile, renderNoteBody } from "./render";
import { EXPORT_CSS } from "./style";
import { bundleAttachments, bundleText, TEXTBUNDLE_INFO } from "./textbundle";
import { type ZipEntry, zipStore } from "./zip";

export type { ExportNote };
export type ExportFormat = "markdown" | "html" | "textbundle" | "print";

function fileBase(note: ExportNote): string {
  return note.slug || "note";
}

function download(name: string, blob: Blob) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.rel = "noopener";
  document.body.append(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 30_000);
}

async function textPack(note: ExportNote): Promise<Blob> {
  const enc = new TextEncoder();
  const bundle = `${fileBase(note)}.textbundle/`;
  const assets: ZipEntry[] = [];
  const included = new Set<string>();
  if (note.projectId !== null) {
    const names = bundleAttachments(note.content, note.dir);
    const files = await Promise.all(
      names.map(async (name) => {
        try {
          const res = await fetch(`/api/v1/projects/${note.projectId}/attachments/${name}`, {
            credentials: "same-origin",
          });
          return res.ok ? { name, data: new Uint8Array(await res.arrayBuffer()) } : null;
        } catch {
          return null; // the link stays as stored
        }
      }),
    );
    for (const f of files) {
      if (!f) continue;
      included.add(f.name);
      assets.push({ name: `${bundle}assets/${f.name}`, data: f.data });
    }
  }
  const entries: ZipEntry[] = [
    { name: bundle, data: new Uint8Array() },
    {
      name: `${bundle}info.json`,
      data: enc.encode(`${JSON.stringify(TEXTBUNDLE_INFO, null, 2)}\n`),
    },
    { name: `${bundle}text.md`, data: enc.encode(bundleText(note.content, note.dir, included)) },
  ];
  if (assets.length > 0)
    entries.push({ name: `${bundle}assets/`, data: new Uint8Array() }, ...assets);
  const zip = zipStore(entries);
  return new Blob([zip.buffer as ArrayBuffer], { type: "application/zip" });
}

const PRINT_ROOT = "bedocu-print";

/** Waits until the images under root are loaded (or failed), at most ms. */
function imagesReady(root: HTMLElement, ms: number): Promise<unknown> {
  const pending = [...root.querySelectorAll("img")].map((img) =>
    img.complete ? null : img.decode().catch(() => {}),
  );
  return Promise.race([
    Promise.all(pending),
    new Promise((resolve) => window.setTimeout(resolve, ms)),
  ]);
}

/**
 * Print: the rendered note in a print-only root; the print stylesheet
 * (index.css) hides the rest of the app while html.printing is set.
 */
async function printNote(note: ExportNote) {
  const body = await renderNoteBody(note, false);
  document.getElementById(PRINT_ROOT)?.remove();
  const root = document.createElement("div");
  root.id = PRINT_ROOT;
  const style = document.createElement("style");
  style.textContent = EXPORT_CSS;
  const main = document.createElement("main");
  main.className = "bx";
  main.innerHTML = exportMain(note, body); // sanitized by renderNoteBody, title escaped
  root.append(style, main);
  document.body.append(root);
  const html = document.documentElement;
  html.classList.add("printing");
  await imagesReady(main, 5000);
  const done = () => {
    html.classList.remove("printing");
    root.remove();
  };
  window.addEventListener("afterprint", done, { once: true });
  window.print();
}

export async function runExport(format: ExportFormat, note: ExportNote): Promise<void> {
  const base = fileBase(note);
  switch (format) {
    case "markdown":
      download(`${base}.md`, new Blob([note.content], { type: "text/markdown;charset=utf-8" }));
      return;
    case "html":
      download(
        `${base}.html`,
        new Blob([await renderHtmlFile(note)], { type: "text/html;charset=utf-8" }),
      );
      return;
    case "textbundle":
      download(`${base}.textpack`, await textPack(note));
      return;
    case "print":
      await printNote(note);
      return;
  }
}
