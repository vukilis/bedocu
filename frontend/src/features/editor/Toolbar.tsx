import {
  BoldIcon,
  CodeIcon,
  Heading1Icon,
  Heading2Icon,
  Heading3Icon,
  ImageIcon,
  ItalicIcon,
  LinkIcon,
  ListIcon,
  ListOrderedIcon,
  ListTodoIcon,
  type LucideIcon,
  MinusIcon,
  PaperclipIcon,
  SquareCodeIcon,
  StrikethroughIcon,
  TableIcon,
  TextQuoteIcon,
} from "lucide-react";
import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { EmbedButton } from "@/features/embeds/EmbedButton";
import { formatCombo, type ShortcutId, type ShortcutMap } from "@/lib/shortcuts";
import { useShortcuts } from "@/lib/use-shortcuts";
import type { FormatAction } from "./format";

/** Buttons per group: action, label, icon; the shortcut comes from the user's map. */
const GROUPS: [FormatAction, string, LucideIcon][][] = [
  [
    ["bold", "Bold", BoldIcon],
    ["italic", "Italic", ItalicIcon],
    ["strike", "Strikethrough", StrikethroughIcon],
  ],
  [
    ["h1", "Heading 1", Heading1Icon],
    ["h2", "Heading 2", Heading2Icon],
    ["h3", "Heading 3", Heading3Icon],
  ],
  [
    ["link", "Link", LinkIcon],
    ["image", "Image", ImageIcon],
    ["code", "Inline code", CodeIcon],
    ["codeblock", "Code block", SquareCodeIcon],
    ["quote", "Quote", TextQuoteIcon],
  ],
  [
    ["bullet", "Bullet list", ListIcon],
    ["numbered", "Numbered list", ListOrderedIcon],
    ["task", "Task list", ListTodoIcon],
    ["table", "Table", TableIcon],
    ["hr", "Horizontal rule", MinusIcon],
  ],
];

/** The formatted shortcut of a toolbar action, "" when it has none. */
function shortcutOf(keys: ShortcutMap, action: FormatAction): string {
  return action in keys ? formatCombo(keys[action as ShortcutId]) : "";
}

/**
 * Markdown formatting buttons, plus an attach button when `onAttach` is set
 * (shown disabled, with `attachDisabled` as its tooltip, when that is set)
 * and an embed button when `onEmbed` is set and an embed provider is on;
 * `end` holds view toggles on the right.
 */
export function Toolbar({
  onAction,
  onAttach,
  attachDisabled,
  onEmbed,
  disabled,
  end,
}: {
  onAction: (action: FormatAction) => void;
  onAttach?: () => void;
  attachDisabled?: string;
  onEmbed?: (url: string) => void;
  disabled?: boolean;
  end?: ReactNode;
}) {
  const keys = useShortcuts();
  return (
    <div
      role="toolbar"
      aria-label="Formatting"
      className="flex items-center gap-0.5 overflow-x-auto border-b px-2 py-1"
    >
      {GROUPS.map((group, gi) => (
        <div key={group[0]?.[0]} className="flex items-center gap-0.5">
          {gi > 0 && <span className="mx-1 h-5 w-px bg-border" aria-hidden="true" />}
          {group.map(([action, label, Icon]) => {
            const shortcut = shortcutOf(keys, action);
            return (
              <Button
                key={action}
                type="button"
                variant="ghost"
                size="icon"
                className="size-8 shrink-0"
                disabled={disabled}
                title={shortcut ? `${label} (${shortcut})` : label}
                aria-label={label}
                // Keep the editor's selection: don't move focus to the button.
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => onAction(action)}
              >
                <Icon />
              </Button>
            );
          })}
        </div>
      ))}
      {onAttach && (
        <div className="flex items-center gap-0.5">
          <span className="mx-1 h-5 w-px bg-border" aria-hidden="true" />
          {/* The wrapper carries the tooltip: a disabled button gets no pointer events. */}
          <span className="flex" title={attachDisabled}>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="size-8 shrink-0"
              disabled={disabled || attachDisabled !== undefined}
              title={
                attachDisabled === undefined
                  ? "Attach files (images at the cursor, other files at the end)"
                  : undefined
              }
              aria-label={
                attachDisabled === undefined ? "Attach files" : `Attach files — ${attachDisabled}`
              }
              onMouseDown={(e) => e.preventDefault()}
              onClick={onAttach}
            >
              <PaperclipIcon />
            </Button>
          </span>
        </div>
      )}
      {onEmbed && <EmbedButton onInsert={onEmbed} disabled={disabled} />}
      <div className="ml-auto flex shrink-0 items-center gap-0.5 pl-2">{end}</div>
    </div>
  );
}
