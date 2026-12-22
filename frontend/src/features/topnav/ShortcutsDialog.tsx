import { Link } from "@tanstack/react-router";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  FIXED_SHORTCUTS,
  formatCombo,
  SCOPE_LABELS,
  SHORTCUTS,
  type ShortcutScope,
} from "@/lib/shortcuts";
import { useShortcuts } from "@/lib/use-shortcuts";

const SCOPES: readonly ShortcutScope[] = ["global", "read", "sidebar", "editor"];

/**
 * Read-only list of every shortcut with the user's own keys (lazy: opened
 * from the user menu or the shortcuts_help shortcut). Changing them lives
 * in Settings → Shortcuts.
 */
export default function ShortcutsDialog({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const current = useShortcuts();
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[85dvh] flex-col gap-4 sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Keyboard shortcuts</DialogTitle>
          <DialogDescription>
            Your keys.{" "}
            <Link
              to="/settings"
              search={{ tab: "shortcuts" }}
              onClick={() => onOpenChange(false)}
              className="text-foreground underline underline-offset-4"
            >
              Change them in Settings
            </Link>
          </DialogDescription>
        </DialogHeader>
        <div className="-mx-6 min-h-0 flex-1 overflow-y-auto px-6">
          <div className="grid gap-x-8 gap-y-5 sm:grid-cols-2">
            {SCOPES.map((scope) => (
              <section key={scope} aria-labelledby={`shortcuts-${scope}`}>
                <h3
                  id={`shortcuts-${scope}`}
                  className="mb-1 font-medium text-muted-foreground text-xs"
                >
                  {SCOPE_LABELS[scope]}
                </h3>
                <dl className="flex flex-col divide-y">
                  {SHORTCUTS.filter((s) => s.scope === scope).map((s) => (
                    <Row key={s.id} label={s.label} keys={formatCombo(current[s.id])} />
                  ))}
                  {FIXED_SHORTCUTS[scope]?.map(([keys, label]) => (
                    <Row key={keys} label={label} keys={keys} />
                  ))}
                </dl>
              </section>
            ))}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}

function Row({ label, keys }: { label: string; keys: string }) {
  return (
    <div className="flex items-center justify-between gap-4 py-1.5">
      <dt className="text-sm">{label}</dt>
      <dd>
        {keys ? (
          <kbd className="rounded border bg-muted/40 px-1.5 py-0.5 font-sans text-xs">{keys}</kbd>
        ) : (
          <span className="text-muted-foreground text-xs">Off</span>
        )}
      </dd>
    </div>
  );
}
