// Document types: label, icon and starter content per type. Icons are
// imported by subpath so the sidebar (entry graph) stays off the icons chunk.
import FileTextIcon from "lucide-react/icons/file-text";
import ListChecksIcon from "lucide-react/icons/list-checks";
import TerminalIcon from "lucide-react/icons/terminal";
import WorkflowIcon from "lucide-react/icons/workflow";
import type { DocType } from "@/lib/api/types";

export const DEFAULT_DOC_TYPE: DocType = "documentation";

interface DocTypeInfo {
  type: DocType;
  label: string;
  Icon: typeof FileTextIcon;
}

/** Every type, in display order. */
export const DOC_TYPES: readonly DocTypeInfo[] = [
  { type: "documentation", label: "Documentation", Icon: FileTextIcon },
  { type: "install", label: "Install procedure", Icon: TerminalIcon },
  { type: "diagram", label: "Diagram", Icon: WorkflowIcon },
  { type: "todo", label: "To-do list", Icon: ListChecksIcon },
];

export function isDocType(v: unknown): v is DocType {
  return DOC_TYPES.some((t) => t.type === v);
}

/** The type's label and icon; an unknown or missing type reads as documentation. */
export function docTypeInfo(type: DocType | undefined): DocTypeInfo {
  return DOC_TYPES.find((t) => t.type === type) ?? (DOC_TYPES[0] as DocTypeInfo);
}

/** The content a new, still empty note of this type starts with ("" = none). */
export function starterContent(type: DocType): string {
  switch (type) {
    case "install":
      return [
        "## Prerequisites",
        "",
        "- ",
        "",
        "## 1. Install",
        "",
        "```bash os=linux",
        "sudo apt install example",
        "```",
        "",
        "## 2. Verify",
        "",
        "```bash os=linux",
        "example --version",
        "```",
        "",
      ].join("\n");
    case "diagram":
      return ["```mermaid", "flowchart LR", "  A --> B", "```", ""].join("\n");
    case "todo":
      return [
        "## To do",
        "",
        "- [ ] First task",
        "- [ ] Second task",
        "",
        "## Done",
        "",
        "- [x] Finished task",
        "",
      ].join("\n");
    default:
      return "";
  }
}

/** Whether content is empty or still exactly a type's starter, so switching type may replace it. */
export function isStarterOrEmpty(content: string): boolean {
  return content.trim() === "" || DOC_TYPES.some((t) => content === starterContent(t.type));
}
