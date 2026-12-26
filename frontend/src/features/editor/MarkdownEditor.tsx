// The Monaco Markdown editor. Default export, loaded with React.lazy so that
// Monaco ends up in its own chunk.
import Editor, { type OnMount } from "@monaco-editor/react";
import { type Ref, useEffect, useImperativeHandle, useRef, useState } from "react";
import { tagQueryAt } from "@/features/tags/parse";
import type { TagCount } from "@/lib/api/types";
import { parseCombo, SHORTCUTS, type ShortcutId } from "@/lib/shortcuts";
import { useShortcuts } from "@/lib/use-shortcuts";
import { emojiQueryAt, emojiSuggestions } from "./emoji";
import { applyFormat, type FormatAction, insertParagraph, type TextState } from "./format";
import { appendBlock, isInlineUpload } from "./links";
import { type MentionSuggestion, mentionQueryAt } from "./mentions";
import { ensureMonacoTheme, monaco } from "./monaco";
import { EDGE_PX, type ScrollPos } from "./scroll-sync";
import { type SelectionStats, selectionStats } from "./stats";

type CodeEditor = monaco.editor.IStandaloneCodeEditor;

/** Imperative API for the toolbar and file uploads. */
export interface EditorHandle {
  format(action: FormatAction): void;
  focus(): void;
  /** Inserts a paragraph of its own at the caret (embeds). */
  insertParagraph(block: string): void;
  /** Uploads files (toolbar button): images at the caret, other files at the end. */
  upload(files: File[]): void;
  /** Scrolls to a source position (synced scroll from the preview); fires no onScrollSync. */
  scrollTo(pos: ScrollPos): void;
}

export interface MarkdownEditorProps {
  value: string;
  onChange: (value: string) => void;
  readOnly?: boolean;
  /** px (editor_text_size preference). */
  fontSize: number;
  /** editor_line_numbers preference. */
  lineNumbers?: boolean;
  /** editor_word_wrap preference. */
  wordWrap?: boolean;
  /** shiki theme name (syntax_theme preference). */
  syntaxTheme: string;
  /** Fallback Monaco theme while the syntax theme loads. */
  dark: boolean;
  handleRef?: Ref<EditorHandle | null>;
  /**
   * Uploads a pasted or dropped file and returns the Markdown to insert, or
   * null on failure (the caller shows the error). Absent: files are ignored.
   */
  uploadFile?: (file: File) => Promise<string | null>;
  /** Scroll position (top source line + ratio), for the preview's synced scroll. */
  onScrollSync?: (pos: ScrollPos) => void;
  onSave?: () => void;
  /** Items for the "@" autocomplete (users and notes); absent: no autocomplete. */
  mentionSuggestions?: () => Promise<MentionSuggestion[]>;
  /** Known tags for the "#tag" autocomplete; absent: no autocomplete. */
  tagSuggestions?: () => Promise<TagCount[]>;
  /** Custom emojis for the ":name" autocomplete; absent or empty: none. */
  emojis?: readonly EmojiItem[];
  /** Word and character count of the selection (null when nothing is selected). */
  onSelectionStats?: (stats: SelectionStats | null) => void;
}

/** A custom emoji as the ":name" autocomplete needs it. */
export interface EmojiItem {
  name: string;
  url: string;
}

const { KeyMod, KeyCode } = monaco;

/** Formatting actions with a keyboard shortcut (ids as in lib/shortcuts.ts). */
const FORMAT_SHORTCUTS = [
  "bold",
  "italic",
  "strike",
  "code",
  "link",
  "codeblock",
  "h1",
  "h2",
  "h3",
  "numbered",
  "bullet",
  "task",
  "quote",
] as const satisfies readonly (FormatAction & ShortcutId)[];

/** A combo as a Monaco keybinding; none for "" (disabled) or a bad combo. */
function keybindings(combo: string): number[] {
  const p = parseCombo(combo);
  if (!p) return [];
  const code: number | undefined = KeyCode[p.code as keyof typeof KeyCode];
  if (code === undefined) return [];
  return [
    (p.mod ? KeyMod.CtrlCmd : 0) | (p.alt ? KeyMod.Alt : 0) | (p.shift ? KeyMod.Shift : 0) | code,
  ];
}

/** Applies a formatting action (or another change) as one undoable edit (only the changed span is replaced). */
function format(ed: CodeEditor, action: FormatAction | ((s: TextState) => TextState)) {
  const model = ed.getModel();
  const sel = ed.getSelection();
  if (!model || !sel || ed.getOption(monaco.editor.EditorOption.readOnly)) return;
  const text = model.getValue();
  const a = model.getOffsetAt(sel.getStartPosition());
  const b = model.getOffsetAt(sel.getEndPosition());
  const state = { text, start: a, end: b };
  const next = typeof action === "function" ? action(state) : applyFormat(state, action);

  // Common prefix/suffix → a single minimal replacement.
  let p = 0;
  const max = Math.min(text.length, next.text.length);
  while (p < max && text.charCodeAt(p) === next.text.charCodeAt(p)) p++;
  let s = 0;
  while (
    s < max - p &&
    text.charCodeAt(text.length - 1 - s) === next.text.charCodeAt(next.text.length - 1 - s)
  ) {
    s++;
  }
  const from = model.getPositionAt(p);
  const to = model.getPositionAt(text.length - s);
  ed.pushUndoStop();
  ed.executeEdits("toolbar", [
    {
      range: monaco.Range.fromPositions(from, to),
      text: next.text.slice(p, next.text.length - s),
      forceMoveMarkers: true,
    },
  ]);
  ed.pushUndoStop();
  const start = model.getPositionAt(next.start);
  const end = model.getPositionAt(next.end);
  ed.setSelection(monaco.Selection.fromPositions(start, end));
  ed.revealPositionInCenterIfOutsideViewport(end);
  ed.focus();
}

let uploadSeq = 0;

/**
 * Uploads files into the note: images are embedded at the caret (replacing
 * the selection), other files are linked at the end of the note. A
 * placeholder marks each upload until its link is known.
 */
async function insertUploads(
  ed: CodeEditor,
  files: File[],
  upload: (f: File) => Promise<string | null>,
) {
  const model = ed.getModel();
  if (!model) return;
  const jobs = files.map((f) => {
    const inline = isInlineUpload(f.type);
    const placeholder = `${inline ? "!" : ""}[Uploading ${f.name.replace(/[[\]\n]/g, "")} #${++uploadSeq}…]()`;
    return { f, inline, placeholder };
  });
  const images = jobs.filter((j) => j.inline).map((j) => j.placeholder);
  const others = jobs.filter((j) => !j.inline).map((j) => j.placeholder);

  ed.pushUndoStop();
  if (images.length > 0) {
    const sel = ed.getSelection() ?? new monaco.Selection(1, 1, 1, 1);
    ed.executeEdits("upload", [{ range: sel, text: images.join("\n"), forceMoveMarkers: true }]);
  }
  if (others.length > 0) {
    const end = model.getFullModelRange().getEndPosition();
    const keep = ed.getSelections();
    ed.executeEdits(
      "upload",
      [
        {
          range: monaco.Range.fromPositions(end, end),
          text: appendBlock(model.getValue(), others.join("\n\n")),
        },
      ],
      // The caret stays where the user was typing.
      () => keep,
    );
    if (images.length === 0) ed.revealLineInCenterIfOutsideViewport(model.getLineCount());
  }
  ed.pushUndoStop();

  await Promise.all(
    jobs.map(async ({ f, placeholder }) => {
      const md = await upload(f);
      const m = model.isDisposed()
        ? null
        : model.findMatches(placeholder, false, false, true, null, false)[0];
      if (!m) return;
      let range: monaco.IRange = m.range;
      // A failed upload alone on its line takes the line with it.
      const line = m.range.startLineNumber;
      if (md === null && model.getLineContent(line) === placeholder) {
        range =
          line < model.getLineCount()
            ? new monaco.Range(line, 1, line + 1, 1)
            : line > 1
              ? new monaco.Range(
                  line - 1,
                  model.getLineMaxColumn(line - 1),
                  line,
                  m.range.endColumn,
                )
              : m.range;
      }
      ed.executeEdits("upload", [{ range, text: md ?? "" }]);
    }),
  );
}

/**
 * The "@" autocomplete of one editor: users ("@name ") and notes
 * ("[Title](relative.md)"). Monaco providers are global per language, so it
 * answers only for this editor's model.
 */
function registerMentions(
  ed: CodeEditor,
  source: () => (() => Promise<MentionSuggestion[]>) | undefined,
): monaco.IDisposable {
  const { CompletionItemKind } = monaco.languages;
  return monaco.languages.registerCompletionItemProvider("markdown", {
    triggerCharacters: ["@"],
    provideCompletionItems: async (model, position) => {
      const load = source();
      if (!load || model !== ed.getModel() || ed.getOption(monaco.editor.EditorOption.readOnly)) {
        return { suggestions: [] };
      }
      const before = model.getLineContent(position.lineNumber).slice(0, position.column - 1);
      const at = mentionQueryAt(before);
      if (!at) return { suggestions: [] };
      const range = new monaco.Range(
        position.lineNumber,
        at.start + 1,
        position.lineNumber,
        position.column,
      );
      const items = await load();
      return {
        suggestions: items.map((s) => ({
          label: { label: s.label, description: s.detail },
          kind: s.kind === "user" ? CompletionItemKind.User : CompletionItemKind.File,
          filterText: s.filterText,
          insertText: s.insertText,
          sortText: s.sortText,
          range,
        })),
      };
    },
  });
}

/** Whether the caret (line lineNumber, text before it) is in fenced or inline code. */
function inCode(model: monaco.editor.ITextModel, lineNumber: number, before: string): boolean {
  let fence = "";
  for (let i = 1; i < lineNumber; i++) {
    const m = /^ {0,3}(`{3,}|~{3,})/.exec(model.getLineContent(i));
    if (!m?.[1]) continue;
    if (fence === "") fence = m[1];
    else if (m[1][0] === fence[0] && m[1].length >= fence.length) fence = "";
  }
  if (fence !== "") return true;
  return ((before.match(/`/g)?.length ?? 0) & 1) === 1;
}

/**
 * The "#tag" autocomplete of one editor: the known tags ("#tag "). Not in
 * code, not after a letter ("C#"), not for a bare "#" at the start of a line
 * (a heading is likelier).
 */
function registerTags(
  ed: CodeEditor,
  source: () => (() => Promise<TagCount[]>) | undefined,
): monaco.IDisposable {
  const { CompletionItemKind } = monaco.languages;
  return monaco.languages.registerCompletionItemProvider("markdown", {
    triggerCharacters: ["#"],
    provideCompletionItems: async (model, position) => {
      const load = source();
      if (!load || model !== ed.getModel() || ed.getOption(monaco.editor.EditorOption.readOnly)) {
        return { suggestions: [] };
      }
      const before = model.getLineContent(position.lineNumber).slice(0, position.column - 1);
      const at = tagQueryAt(before);
      if (!at || (at.query === "" && before.slice(0, at.start).trim() === "")) {
        return { suggestions: [] };
      }
      if (inCode(model, position.lineNumber, before)) return { suggestions: [] };
      const range = new monaco.Range(
        position.lineNumber,
        at.start + 1,
        position.lineNumber,
        position.column,
      );
      const tags = await load();
      return {
        suggestions: tags.map((t, i) => ({
          label: {
            label: `#${t.tag}`,
            description: `${t.count} ${t.count === 1 ? "note" : "notes"}`,
          },
          kind: CompletionItemKind.Keyword,
          filterText: `#${t.tag}`,
          insertText: `#${t.tag} `,
          sortText: `3${String(i).padStart(5, "0")}`,
          range,
        })),
      };
    },
  });
}

/**
 * The ":name" autocomplete of one editor (custom emojis). Monaco's quick
 * suggestions are off, so typing the first name character after ":" opens
 * the widget (see onMount); typing on narrows it.
 */
function registerEmojis(
  ed: CodeEditor,
  source: () => readonly EmojiItem[] | undefined,
): monaco.IDisposable {
  const { CompletionItemKind } = monaco.languages;
  return monaco.languages.registerCompletionItemProvider("markdown", {
    provideCompletionItems: (model, position) => {
      const emojis = source();
      if (!emojis?.length || model !== ed.getModel()) return { suggestions: [] };
      const before = model.getLineContent(position.lineNumber).slice(0, position.column - 1);
      const at = emojiQueryAt(before);
      if (!at) return { suggestions: [] };
      const range = new monaco.Range(
        position.lineNumber,
        at.start + 1,
        position.lineNumber,
        position.column,
      );
      return {
        suggestions: emojiSuggestions(emojis, at.query).map((s, i) => ({
          label: { label: s.label, description: "Custom emoji" },
          kind: CompletionItemKind.Constant,
          filterText: s.label,
          insertText: s.insertText,
          sortText: `2${String(i).padStart(5, "0")}`,
          range,
        })),
      };
    },
  });
}

/** Opens the suggest widget when a change typed the first character of a ":name". */
function triggerEmojiSuggest(ed: CodeEditor, e: monaco.editor.IModelContentChangedEvent) {
  const change = e.changes[0];
  const model = ed.getModel();
  const pos = ed.getPosition();
  if (e.changes.length !== 1 || !change || change.text.length !== 1 || !model || !pos) return;
  const before = model.getLineContent(pos.lineNumber).slice(0, pos.column - 1);
  if (emojiQueryAt(before)?.query.length === 1) {
    ed.trigger("emoji", "editor.action.triggerSuggest", {});
  }
}

function hasFiles(dt: DataTransfer | null): dt is DataTransfer {
  return !!dt && Array.from(dt.types).includes("Files");
}

export default function MarkdownEditor({
  value,
  onChange,
  readOnly,
  fontSize,
  lineNumbers = false,
  wordWrap = true,
  syntaxTheme,
  dark,
  handleRef,
  uploadFile,
  onScrollSync,
  onSave,
  mentionSuggestions,
  tagSuggestions,
  emojis,
  onSelectionStats,
}: MarkdownEditorProps) {
  const edRef = useRef<CodeEditor | null>(null);
  const [theme, setTheme] = useState(dark ? "vs-dark" : "vs");
  // Latest callbacks for the listeners registered once on mount.
  const cb = useRef({
    uploadFile,
    onScrollSync,
    onSave,
    mentionSuggestions,
    tagSuggestions,
    emojis,
    onSelectionStats,
  });
  // Set while scrollTo moves the editor, so the scroll is not echoed back.
  const syncing = useRef(false);
  cb.current = {
    uploadFile,
    onScrollSync,
    onSave,
    mentionSuggestions,
    tagSuggestions,
    emojis,
    onSelectionStats,
  };
  const completion = useRef<monaco.IDisposable[]>([]);
  const [editor, setEditor] = useState<CodeEditor | null>(null);
  const keys = useShortcuts();

  // The user's shortcuts, re-registered when they change. Save is handled
  // here too (and preventDefault-ed by Monaco), so the page-level save
  // listener skips it and saves only once.
  useEffect(() => {
    if (!editor) return;
    const actions = FORMAT_SHORTCUTS.map((id) =>
      editor.addAction({
        id: `bedocu.${id}`,
        label: SHORTCUTS.find((s) => s.id === id)?.label ?? id,
        keybindings: keybindings(keys[id]),
        run: () => format(editor, id),
      }),
    );
    actions.push(
      editor.addAction({
        id: "bedocu.save",
        label: "Save",
        keybindings: keybindings(keys.save),
        run: () => cb.current.onSave?.(),
      }),
    );
    return () => {
      for (const a of actions) a.dispose();
    };
  }, [editor, keys]);

  useImperativeHandle(handleRef, () => ({
    format: (action) => {
      if (edRef.current) format(edRef.current, action);
    },
    insertParagraph: (block) => {
      if (edRef.current) format(edRef.current, (s) => insertParagraph(s, block));
    },
    focus: () => edRef.current?.focus(),
    upload: (files) => {
      const ed = edRef.current;
      const fn = cb.current.uploadFile;
      if (ed && fn && files.length > 0 && !ed.getOption(monaco.editor.EditorOption.readOnly)) {
        void insertUploads(ed, files, fn);
        ed.focus();
      }
    },
    scrollTo: (pos) => {
      const ed = edRef.current;
      const model = ed?.getModel();
      if (!ed || !model) return;
      const max = ed.getScrollHeight() - ed.getLayoutInfo().height;
      let top: number;
      if (pos.ratio <= 0) top = 0;
      else if (pos.ratio >= 1) top = max;
      else {
        // Inverse of onDidScrollChange below: line n plus a fraction of its rows.
        const count = model.getLineCount();
        const n = Math.min(Math.max(Math.floor(pos.line) + 1, 1), count);
        const from = ed.getTopForLineNumber(n);
        const to =
          n < count
            ? ed.getTopForLineNumber(n + 1)
            : from + ed.getOption(monaco.editor.EditorOption.lineHeight);
        top = from + Math.min(Math.max(pos.line - (n - 1), 0), 1) * (to - from);
      }
      syncing.current = true;
      try {
        ed.setScrollTop(Math.min(Math.max(top, 0), Math.max(max, 0)));
      } finally {
        syncing.current = false;
      }
    },
  }));

  useEffect(() => {
    let live = true;
    ensureMonacoTheme(syntaxTheme).then(
      (id) => live && setTheme(id),
      () => {}, // keep the fallback theme
    );
    return () => {
      live = false;
    };
  }, [syntaxTheme]);

  const onMount: OnMount = (ed) => {
    edRef.current = ed;
    completion.current = [
      registerMentions(ed, () => cb.current.mentionSuggestions),
      registerEmojis(ed, () => cb.current.emojis),
      registerTags(ed, () => cb.current.tagSuggestions),
      ed.onDidChangeModelContent((e) => {
        if (cb.current.emojis?.length && !e.isFlush && !e.isUndoing && !e.isRedoing) {
          triggerEmojiSuggest(ed, e);
        }
      }),
    ];
    // Selection count: once per frame, and only while someone listens.
    let frame = 0;
    let hadSelection = false;
    const countSelection = () => {
      frame = 0;
      const report = cb.current.onSelectionStats;
      const model = ed.getModel();
      if (!report || !model) return;
      const texts: string[] = [];
      for (const sel of ed.getSelections() ?? []) {
        if (!sel.isEmpty()) {
          texts.push(model.getValueInRange(sel, monaco.editor.EndOfLinePreference.LF));
        }
      }
      if (texts.length === 0) {
        if (hadSelection) report(null);
        hadSelection = false;
        return;
      }
      hadSelection = true;
      report(selectionStats(texts));
    };
    completion.current.push(
      ed.onDidChangeCursorSelection(() => {
        if (cb.current.onSelectionStats && !frame) frame = requestAnimationFrame(countSelection);
      }),
      {
        dispose: () => {
          cancelAnimationFrame(frame);
          if (hadSelection) cb.current.onSelectionStats?.(null);
        },
      },
    );
    setEditor(ed);
    ed.onDidScrollChange((e) => {
      const sync = cb.current.onScrollSync;
      const model = ed.getModel();
      if (!e.scrollTopChanged || !sync || !model || syncing.current) return;
      const top = e.scrollTop;
      const max = e.scrollHeight - ed.getLayoutInfo().height;
      let ratio = max > 0 ? top / max : 0;
      if (top <= EDGE_PX) ratio = 0;
      else if (top >= max - EDGE_PX) ratio = 1;
      // The model line at the viewport's top, plus how far into it (a wrapped
      // line spans several rows): getTopForLineNumber counts wrapping.
      const count = model.getLineCount();
      const first = ed.getVisibleRanges()[0]?.startLineNumber ?? 1;
      let n = first;
      while (n < count && ed.getTopForLineNumber(n + 1) <= top) n++;
      const from = ed.getTopForLineNumber(n);
      const to = n < count ? ed.getTopForLineNumber(n + 1) : from + 1;
      const frac = to > from ? Math.min(Math.max((top - from) / (to - from), 0), 1) : 0;
      sync({ line: n - 1 + frac, lineCount: count, ratio });
    });

    const node = ed.getContainerDomNode();
    const upload = (files: File[]) => {
      const fn = cb.current.uploadFile;
      if (fn && files.length > 0 && !ed.getOption(monaco.editor.EditorOption.readOnly)) {
        void insertUploads(ed, files, fn);
      }
    };
    node.addEventListener(
      "paste",
      (e) => {
        const files = Array.from(e.clipboardData?.files ?? []);
        if (files.length === 0 || !cb.current.uploadFile) return;
        e.preventDefault();
        e.stopPropagation();
        upload(files);
      },
      true,
    );
    node.addEventListener(
      "dragover",
      (e) => {
        if (!hasFiles(e.dataTransfer)) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = cb.current.uploadFile ? "copy" : "none";
      },
      true,
    );
    node.addEventListener(
      "drop",
      (e) => {
        if (!hasFiles(e.dataTransfer)) return;
        e.preventDefault();
        e.stopPropagation();
        const target = ed.getTargetAtClientPoint(e.clientX, e.clientY);
        if (target?.position) ed.setPosition(target.position);
        upload(Array.from(e.dataTransfer.files));
      },
      true,
    );
  };

  useEffect(
    () => () => {
      edRef.current = null;
      for (const d of completion.current) d.dispose();
    },
    [],
  );

  return (
    <Editor
      value={value}
      onChange={(v) => onChange(v ?? "")}
      language="markdown"
      theme={theme}
      onMount={onMount}
      loading={null}
      options={{
        readOnly,
        fontSize,
        lineHeight: Math.round(fontSize * 1.6),
        fontFamily: "ui-monospace, SFMono-Regular, Menlo, Consolas, 'Liberation Mono', monospace",
        wordWrap: wordWrap ? "on" : "off",
        wrappingIndent: "same",
        minimap: { enabled: false },
        lineNumbers: lineNumbers ? "on" : "off",
        lineNumbersMinChars: 3,
        glyphMargin: false,
        folding: false,
        lineDecorationsWidth: 12,
        renderLineHighlight: "none",
        scrollBeyondLastLine: false,
        automaticLayout: true,
        padding: { top: 16, bottom: 16 },
        overviewRulerLanes: 0,
        hideCursorInOverviewRuler: true,
        scrollbar: { verticalScrollbarSize: 10, horizontalScrollbarSize: 10 },
        quickSuggestions: false,
        suggestOnTriggerCharacters: true,
        wordBasedSuggestions: "off",
        occurrencesHighlight: "off",
        selectionHighlight: false,
        unicodeHighlight: { ambiguousCharacters: false, invisibleCharacters: false },
        dragAndDrop: true,
        dropIntoEditor: { enabled: false },
        pasteAs: { enabled: false },
        placeholder: "Write Markdown…",
        accessibilitySupport: "auto",
        tabSize: 2,
      }}
    />
  );
}
