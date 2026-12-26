import { MonitorPlayIcon } from "lucide-react";
import { type ComponentProps, lazy, Suspense, useState } from "react";
import { Button } from "@/components/ui/button";
import { loadPreview } from "@/features/editor/preload";
import { useClientConfig } from "@/lib/api/config";

const EmbedDialog = lazy(async () => {
  const [{ EmbedDialog: Dialog }, rules] = await Promise.all([
    import("./EmbedDialog"),
    loadPreview(), // holds the matching rules
  ]);
  type Props = Omit<ComponentProps<typeof Dialog>, "rules">;
  return { default: (props: Props) => <Dialog rules={rules} {...props} /> };
});

/** The toolbar's embed button; nothing while every provider is off. */
export function EmbedButton({
  onInsert,
  disabled,
}: {
  onInsert: (url: string) => void;
  disabled?: boolean;
}) {
  const enabled = useClientConfig().data?.embeds ?? [];
  const [open, setOpen] = useState(false);
  if (enabled.length === 0) return null;
  return (
    <>
      <Button
        type="button"
        variant="ghost"
        size="icon"
        className="size-8 shrink-0"
        disabled={disabled}
        title="Embed a video or document"
        aria-label="Embed a video or document"
        onClick={() => setOpen(true)}
      >
        <MonitorPlayIcon />
      </Button>
      {open && (
        <Suspense>
          <EmbedDialog enabled={enabled} onInsert={onInsert} onClose={() => setOpen(false)} />
        </Suspense>
      )}
    </>
  );
}
