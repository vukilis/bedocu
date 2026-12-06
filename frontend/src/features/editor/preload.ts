// Kept tiny and free of other imports: route loaders (which stay in the
// entry chunk) import it to start fetching the Monaco chunk early.

export const loadMarkdownEditor = () => import("./MarkdownEditor");

/** Starts downloading the editor chunk (call from route loaders). */
export function preloadEditor() {
  void loadMarkdownEditor();
}
