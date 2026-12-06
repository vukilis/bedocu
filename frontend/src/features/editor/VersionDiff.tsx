// Monaco diff of a version against the current draft. Default export for
// React.lazy (shares the Monaco chunk with the editor).
import { DiffEditor, type DiffOnMount } from "@monaco-editor/react";
import { useEffect, useRef, useState } from "react";
import { ensureMonacoTheme } from "./monaco";

export default function VersionDiff({
  original,
  modified,
  syntaxTheme,
  dark,
  fontSize,
}: {
  original: string;
  modified: string;
  syntaxTheme: string;
  dark: boolean;
  fontSize: number;
}) {
  const [theme, setTheme] = useState(dark ? "vs-dark" : "vs");
  // The library disposes the models before resetting the widget, which
  // throws "TextModel got disposed before DiffEditorWidget model got reset";
  // keep them and dispose them after the widget is gone.
  const models = useRef<ReturnType<Parameters<DiffOnMount>[0]["getModel"]>>(null);
  useEffect(
    () => () => {
      const m = models.current;
      window.setTimeout(() => {
        m?.original.dispose();
        m?.modified.dispose();
      });
    },
    [],
  );
  useEffect(() => {
    let live = true;
    ensureMonacoTheme(syntaxTheme).then(
      (id) => live && setTheme(id),
      () => {},
    );
    return () => {
      live = false;
    };
  }, [syntaxTheme]);

  return (
    <DiffEditor
      original={original}
      modified={modified}
      language="markdown"
      theme={theme}
      loading={null}
      keepCurrentOriginalModel
      keepCurrentModifiedModel
      onMount={(ed) => {
        models.current = ed.getModel();
      }}
      options={{
        readOnly: true,
        originalEditable: false,
        renderSideBySide: true,
        useInlineViewWhenSpaceIsLimited: true,
        wordWrap: "on",
        diffWordWrap: "on",
        minimap: { enabled: false },
        scrollBeyondLastLine: false,
        automaticLayout: true,
        fontSize,
        renderOverviewRuler: false,
        hideUnchangedRegions: { enabled: true },
      }}
    />
  );
}
