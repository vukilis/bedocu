// Table of contents of a rendered note: heading ids and the entries shown.
//
// Heading ids are given in the DOM after render (the Markdown renderer adds
// none): every h1–h6 of the rendered note gets id = headingSlug(text), the
// n-th repeat "<slug>-n" (n from 2), in document order. So "#install" links
// to the first "Install" heading, "#install-2" to the second one. Links in
// the note itself (`[see](#install)`) and URLs with a #hash use those ids.
import type { TocPosition } from "@/lib/api/types";

/** Fewer headings than this: no table of contents. */
export const TOC_MIN_ITEMS = 2;

/** The toc_position preference, "right" when unset or unknown. */
export function tocPosition(v: unknown): TocPosition {
  return v === "left" || v === "off" ? v : "right";
}

/**
 * A heading's anchor id: lower case, diacritics folded (đ → d), every run
 * of other characters a "-". "Šta je novo?" → "sta-je-novo"; no letters or
 * digits → "section".
 */
export function headingSlug(text: string): string {
  const s = text
    .replace(/đ/g, "d")
    .replace(/Đ/g, "D")
    .normalize("NFKD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, "-")
    .replace(/^-+|-+$/g, "");
  return s || "section";
}

/** Ids for headings in document order: a repeated slug gets "-2", "-3", ... (never a taken id). */
export function headingIds(texts: readonly string[]): string[] {
  const used = new Set<string>();
  return texts.map((t) => {
    const base = headingSlug(t);
    let id = base;
    for (let n = 2; used.has(id); n++) id = `${base}-${n}`;
    used.add(id);
    return id;
  });
}

export interface Heading {
  /** 1–6 */
  level: number;
  text: string;
  id: string;
}

export interface TocItem extends Heading {
  /** Indent: 0 for the shallowest level listed. */
  depth: number;
}

/**
 * The entries of the table of contents: h2–h4, plus h1 when the note uses
 * h1 for its sections (the note's title is shown above the body, so most
 * notes start at h2). Empty below TOC_MIN_ITEMS entries.
 */
export function tocItems(headings: readonly Heading[]): TocItem[] {
  const min = headings.some((h) => h.level === 1) ? 1 : 2;
  const listed = headings.filter((h) => h.level >= min && h.level <= 4 && h.text.trim() !== "");
  if (listed.length < TOC_MIN_ITEMS) return [];
  const top = Math.min(...listed.map((h) => h.level));
  return listed.map((h) => ({ ...h, text: h.text.trim(), depth: h.level - top }));
}

/**
 * Gives every heading below root its id (see the top of this file) and
 * returns them. Only ids that differ are written, so a MutationObserver
 * watching the content for new HTML is not woken by it.
 */
export function applyHeadingIds(root: ParentNode): Heading[] {
  const els = Array.from(root.querySelectorAll<HTMLElement>("h1, h2, h3, h4, h5, h6"));
  const texts = els.map((el) => el.textContent ?? "");
  const ids = headingIds(texts);
  return els.map((el, i) => {
    const id = ids[i] as string;
    if (el.id !== id) el.id = id;
    return { level: Number(el.tagName.slice(1)), text: texts[i] as string, id };
  });
}
