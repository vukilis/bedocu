import { FileCodeIcon, FileDownIcon, FileTextIcon, PackageIcon, PrinterIcon } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useEmojiMap } from "@/lib/api/emojis";
import type { DocType } from "@/lib/api/types";
import { DESKTOP_QUERY, useMediaQuery } from "@/lib/use-media-query";
import type { ExportFormat } from "./export/run";
import { useNoteRefs } from "./note-refs";
import { PanelAction, PanelSheet } from "./PanelSheet";

const EXPORTS = [
  { format: "markdown", label: "Markdown", icon: FileTextIcon },
  { format: "html", label: "HTML", icon: FileCodeIcon },
  { format: "textbundle", label: "TextBundle", icon: PackageIcon },
  { format: "print", label: "Print", icon: PrinterIcon },
] as const;

/** The note to export: the saved one in the read view, the draft in the editor. */
export interface ExportMenuNote {
  title: string;
  slug: string;
  content: string;
  type?: DocType;
  project_id: number | null;
  /** Dir relative to the project ([<collection>/][<folder>]) the content's links are written for. */
  dir: string;
}

/**
 * Export icon of a note's header (read view and editor), left of Version
 * history: a dropdown from md up, a bottom panel on phones. Markdown,
 * HTML, TextBundle (.textpack) and Print, all built in the browser; the
 * export code loads on the first click.
 */
export function ExportMenu({ note }: { note: ExportMenuNote }) {
  const desktop = useMediaQuery(DESKTOP_QUERY);
  const [panelOpen, setPanelOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const refs = useNoteRefs(note.project_id, note.dir);
  const emojis = useEmojiMap();

  const run = async (format: ExportFormat) => {
    setPanelOpen(false);
    setBusy(true);
    try {
      const { runExport } = await import("./export/run");
      await runExport(format, {
        title: note.title,
        slug: note.slug,
        content: note.content,
        type: note.type ?? "documentation",
        projectId: note.project_id,
        dir: note.dir,
        noteDir: refs.dir,
        mentions: refs.mentions,
        me: refs.me,
        emojis,
      });
    } catch {
      toast.error("Could not export the note.");
    } finally {
      setBusy(false);
    }
  };

  const trigger = (
    <Button
      type="button"
      variant={!desktop && panelOpen ? "secondary" : "ghost"}
      size="icon"
      className="size-8"
      title="Export"
      aria-label="Export"
      aria-busy={busy || undefined}
      disabled={busy}
      onClick={desktop ? undefined : () => setPanelOpen(true)}
    >
      <FileDownIcon />
    </Button>
  );

  if (!desktop) {
    return (
      <>
        {trigger}
        <PanelSheet open={panelOpen} onOpenChange={setPanelOpen} title="Export">
          {EXPORTS.map((x) => (
            <PanelAction key={x.format} icon={<x.icon />} onClick={() => void run(x.format)}>
              {x.label}
            </PanelAction>
          ))}
        </PanelSheet>
      </>
    );
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>{trigger}</DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-44">
        {EXPORTS.map((x) => (
          <DropdownMenuItem key={x.format} onSelect={() => void run(x.format)}>
            <x.icon />
            {x.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
