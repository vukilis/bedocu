// View toggles shared by the note and template editors: fullscreen and the
// live preview (remembered in localStorage).
import { useEffect, useRef, useState } from "react";
import { loadJSON, saveJSON } from "@/lib/storage";

const PREVIEW_KEY = "editor.preview";

/**
 * Fullscreen and preview toggles. Esc leaves fullscreen, else calls onClose
 * (if given); never when a dialog, menu or editor widget already used it.
 */
export function useViewState(onClose?: () => void) {
  const [fullscreen, setFullscreen] = useState(false);
  const [preview, setPreviewState] = useState(() => loadJSON(PREVIEW_KEY) !== false);
  const setPreview = (on: boolean) => {
    saveJSON(PREVIEW_KEY, on);
    setPreviewState(on);
  };
  const closeRef = useRef(onClose);
  closeRef.current = onClose;
  const fullscreenRef = useRef(fullscreen);
  fullscreenRef.current = fullscreen;
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.key !== "Escape" || e.defaultPrevented || e.isComposing) return;
      if (document.querySelector("[role=dialog], [role=alertdialog]")) return;
      if (fullscreenRef.current) {
        e.preventDefault();
        setFullscreen(false);
      } else if (closeRef.current) {
        e.preventDefault();
        closeRef.current();
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  return { fullscreen, setFullscreen, preview, setPreview };
}
