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
import type { FormatAction } from "./format";

const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform);
const mod = isMac ? "⌘" : "Ctrl+";
const alt = isMac ? "⌥" : "Alt+";
const shift = isMac ? "⇧" : "Shift+";

const GROUPS: [FormatAction, string, LucideIcon, string?][][] = [
  [
    ["bold", "Bold", BoldIcon, `${mod}B`],
    ["italic", "Italic", ItalicIcon, `${mod}I`],
    ["strike", "Strikethrough", StrikethroughIcon, `${mod}${shift}X`],
  ],
  [
    ["h1", "Heading 1", Heading1Icon, `${mod}${alt}1`],
    ["h2", "Heading 2", Heading2Icon, `${mod}${alt}2`],
    ["h3", "Heading 3", Heading3Icon, `${mod}${alt}3`],
  ],
  [
    ["link", "Link", LinkIcon, `${mod}K`],
    ["image", "Image", ImageIcon],
    ["code", "Inline code", CodeIcon, `${mod}E`],
    ["codeblock", "Code block", SquareCodeIcon, `${mod}${alt}C`],
    ["quote", "Quote", TextQuoteIcon, `${mod}${shift}.`],
  ],
  [
    ["bullet", "Bullet list", ListIcon, `${mod}${shift}8`],
    ["numbered", "Numbered list", ListOrderedIcon, `${mod}${shift}7`],
    ["task", "Task list", ListTodoIcon, `${mod}${shift}9`],
    ["table", "Table", TableIcon],
    ["hr", "Horizontal rule", MinusIcon],
  ],
];

/**
 * Markdown formatting buttons, plus an attach button when `onAttach` is set
 * (shown disabled, with `attachDisabled` as its tooltip, when that is set);
 * `end` holds view toggles on the right.
 */
export function Toolbar({
  onAction,
  onAttach,
  attachDisabled,
  disabled,
  end,
}: {
  onAction: (action: FormatAction) => void;
  onAttach?: () => void;
  attachDisabled?: string;
  disabled?: boolean;
  end?: ReactNode;
}) {
  return (
    <div
      role="toolbar"
      aria-label="Formatting"
      className="flex items-center gap-0.5 overflow-x-auto border-b px-2 py-1"
    >
      {GROUPS.map((group, gi) => (
        <div key={group[0]?.[0]} className="flex items-center gap-0.5">
          {gi > 0 && <span className="mx-1 h-5 w-px bg-border" aria-hidden="true" />}
          {group.map(([action, label, Icon, keys]) => (
            <Button
              key={action}
              type="button"
              variant="ghost"
              size="icon"
              className="size-8 shrink-0"
              disabled={disabled}
              title={keys ? `${label} (${keys})` : label}
              aria-label={label}
              // Keep the editor's selection: don't move focus to the button.
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => onAction(action)}
            >
              <Icon />
            </Button>
          ))}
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
      <div className="ml-auto flex shrink-0 items-center gap-0.5 pl-2">{end}</div>
    </div>
  );
}
