import { type FormEvent, useId, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { checkEmbed, type EmbedRules, enabledLabels } from "./check";

/** Asks for the address of an embed; onInsert gets it once a provider that is on accepts it. */
export function EmbedDialog({
  rules,
  enabled,
  onInsert,
  onClose,
}: {
  rules: EmbedRules;
  enabled: readonly string[];
  onInsert: (url: string) => void;
  onClose: () => void;
}) {
  const id = useId();
  const [url, setUrl] = useState("");
  const [error, setError] = useState("");
  const accepted = useRef("");

  const submit = (e: FormEvent) => {
    e.preventDefault();
    e.stopPropagation();
    const problem = checkEmbed(rules, url.trim(), enabled);
    setError(problem);
    if (problem) return;
    accepted.current = url.trim();
    onClose();
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        // Inserted once the dialog has let go of the focus: it goes to the editor.
        onCloseAutoFocus={(e) => {
          if (!accepted.current) return;
          e.preventDefault();
          onInsert(accepted.current);
        }}
      >
        <DialogHeader>
          <DialogTitle>Embed a video or document</DialogTitle>
          <DialogDescription>
            Paste the address of a page from {enabledLabels(rules, enabled)}. Readers see it in the
            note once they press Load.
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="flex flex-col gap-4">
          <div className="flex flex-col gap-2">
            <Label htmlFor={id}>Address</Label>
            <Input
              id={id}
              type="url"
              inputMode="url"
              autoComplete="off"
              placeholder="https://"
              value={url}
              aria-invalid={error !== ""}
              aria-describedby={error ? `${id}-error` : undefined}
              onChange={(e) => {
                setUrl(e.target.value);
                setError("");
              }}
            />
            {error && (
              <p id={`${id}-error`} role="alert" className="text-destructive text-sm">
                {error}
              </p>
            )}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={url.trim() === ""}>
              Insert
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
