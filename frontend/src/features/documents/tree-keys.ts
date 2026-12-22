// Keyboard navigation of a WAI-ARIA tree (the breadcrumb's popover tree):
// a pure function from the visible items and a key to what should happen.

/** One visible tree item, in display order. */
export interface TreeKeyItem {
  /** Depth, 1 = top level. */
  level: number;
  /** true/false for a parent node, null for a leaf. */
  expanded: boolean | null;
  /** Visible text, for type-ahead. */
  label: string;
}

export type TreeKeyAction =
  | { type: "focus"; index: number }
  /** Expand or collapse the item (it is a parent). */
  | { type: "toggle"; index: number };

/**
 * What a key press on items[index] does, or null when the tree doesn't handle
 * the key (Enter, Space and Tab stay native: a parent's button toggles, a
 * note's link opens).
 */
export function treeKeyAction(
  items: readonly TreeKeyItem[],
  index: number,
  key: string,
): TreeKeyAction | null {
  const item = items[index];
  if (!item) return null;
  const last = items.length - 1;
  switch (key) {
    case "ArrowDown":
      return index < last ? { type: "focus", index: index + 1 } : null;
    case "ArrowUp":
      return index > 0 ? { type: "focus", index: index - 1 } : null;
    case "Home":
      return index > 0 ? { type: "focus", index: 0 } : null;
    case "End":
      return index < last ? { type: "focus", index: last } : null;
    case "ArrowRight": {
      if (item.expanded === false) return { type: "toggle", index };
      if (item.expanded === true) {
        const next = items[index + 1];
        return next && next.level > item.level ? { type: "focus", index: index + 1 } : null;
      }
      return null;
    }
    case "ArrowLeft": {
      if (item.expanded === true) return { type: "toggle", index };
      const parent = parentIndex(items, index);
      return parent === null ? null : { type: "focus", index: parent };
    }
    default: {
      // Type-ahead: the next item whose label starts with the typed character.
      if (key.length !== 1 || key === " ") return null;
      const ch = key.toLocaleLowerCase();
      for (let step = 1; step <= last; step++) {
        const i = (index + step) % items.length;
        if (items[i]?.label.trimStart().toLocaleLowerCase().startsWith(ch)) {
          return { type: "focus", index: i };
        }
      }
      return null;
    }
  }
}

/** The closest item above index with a smaller level, or null at the top level. */
export function parentIndex(items: readonly TreeKeyItem[], index: number): number | null {
  const level = items[index]?.level ?? 1;
  for (let i = index - 1; i >= 0; i--) {
    if ((items[i]?.level ?? 1) < level) return i;
  }
  return null;
}
