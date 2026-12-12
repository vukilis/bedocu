// Search in the template picker.
import type { Template } from "@/lib/api/types";

/** Templates whose name or project name contains every word of query (case and accents ignored). */
export function filterTemplates(list: readonly Template[], query: string): Template[] {
  const words = fold(query).split(/\s+/).filter(Boolean);
  if (words.length === 0) return [...list];
  return list.filter((t) => {
    const hay = fold(`${t.name} ${t.project_id === null ? "workspace" : t.project_name}`);
    return words.every((w) => hay.includes(w));
  });
}

/** Lowercases and strips accents (đ → d) for case- and accent-insensitive matching. */
export function fold(s: string): string {
  return s
    .normalize("NFD")
    .replace(/\p{M}/gu, "")
    .replace(/đ/g, "d")
    .replace(/Đ/g, "D")
    .toLowerCase();
}
