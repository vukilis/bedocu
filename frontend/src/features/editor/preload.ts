// Kept tiny and free of other imports: route loaders (which stay in the
// entry chunk) import it to start fetching the Monaco or preview chunk early.

export const loadMarkdownEditor = () => import("./MarkdownEditor");
export const loadPreview = () => import("./Preview");

/** Starts downloading the editor chunk (call from route loaders, or on hover of "Edit"). */
export function preloadEditor() {
  void loadMarkdownEditor();
}

/** Starts downloading the preview chunk (markdown-it + DOMPurify), used by the read view. */
export function preloadPreview() {
  void loadPreview();
}
