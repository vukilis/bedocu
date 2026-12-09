// Self-hosted Monaco: the core API plus only the editor features we use, the
// Markdown language and the generic editor worker. Imported only from the lazily
// loaded editor components, so it never lands in the initial bundle.
// Folding and links are left out (~13 KB gz). Most of the ~820 KB gz chunk (with the suggest widget for "@") is
// Monaco core, which statically includes the diff editor, lists and quick input,
// so dropping more feature imports saves almost nothing (measured 2026-12-06).
import { loader } from "@monaco-editor/react";
import * as monaco from "monaco-editor/editor/editor.api";
import EditorWorker from "monaco-editor/editor/editor.worker?worker";
import "monaco-editor/features/codicon/register";
import "monaco-editor/features/codeEditor/register";
import "monaco-editor/features/clipboard/register";
import "monaco-editor/features/contextmenu/register";
import "monaco-editor/features/cursorUndo/register";
import "monaco-editor/features/diffEditor/register";
import "monaco-editor/features/dnd/register";
import "monaco-editor/features/find/register";
import "monaco-editor/features/linesOperations/register";
import "monaco-editor/features/multicursor/register";
import "monaco-editor/features/placeholderText/register";
import "monaco-editor/features/readOnlyMessage/register";
// The "@" autocomplete (users, notes). features/suggest/register only adds
// inline completions; the suggest widget is this contribution.
import "monaco-editor/editor/contrib/suggest/browser/suggestController";
import "monaco-editor/features/wordOperations/register";
import "monaco-editor/languages/definitions/markdown/register";
import type { ThemeRegistrationRaw } from "shiki/core";
import { loadThemeData, resolveTheme } from "./highlight";
import { monacoThemeFromShiki } from "./monaco-theme";

self.MonacoEnvironment = {
  getWorker: () => new EditorWorker(),
};

// @monaco-editor/react must use this bundle instead of fetching Monaco from a CDN.
loader.config({ monaco });

export { monaco };

const defined = new Set<string>();

/** Monaco theme id for a syntax theme preference ("bedocu-github-dark"). */
export function monacoThemeId(syntaxTheme: string): string {
  return `bedocu-${resolveTheme(syntaxTheme)}`;
}

/** Defines (once) and returns the Monaco theme for a syntax theme preference. */
export async function ensureMonacoTheme(syntaxTheme: string): Promise<string> {
  const id = monacoThemeId(syntaxTheme);
  if (!defined.has(id)) {
    const data: ThemeRegistrationRaw = await loadThemeData(syntaxTheme);
    monaco.editor.defineTheme(id, monacoThemeFromShiki(data));
    defined.add(id);
  }
  return id;
}
