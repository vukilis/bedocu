import { type FormEvent, useId, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { FormError } from "@/features/settings/FormError";
import { useProjects } from "@/lib/api/projects";
import type { Webhook, WebhookList } from "@/lib/api/types";
import { useCreateWebhook, useUpdateWebhook, type WebhookScope } from "@/lib/api/webhooks";
import {
  eventGroups,
  eventLabel,
  formOf,
  groupState,
  patchOf,
  projectIdOf,
  togglePicked,
  urlProblem,
} from "./webhooks";

/** Create (webhook null) or edit a webhook; onCreated gets the secret, shown once. */
export function WebhookDialog({
  scope,
  webhook,
  list,
  onCreated,
  onClose,
}: {
  scope: WebhookScope;
  webhook: Webhook | null;
  list: WebhookList;
  onCreated: (name: string, secret: string) => void;
  onClose: () => void;
}) {
  const id = useId();
  const projects = useProjects().data ?? [];
  const create = useCreateWebhook(scope);
  const update = useUpdateWebhook(scope);
  const [form, setForm] = useState(() => formOf(webhook));
  const offered = list.event_types;
  const hint = urlProblem(form.url, list.allow_private);
  const busy = create.isPending || update.isPending;
  const complete =
    form.name.trim() !== "" && form.url.trim() !== "" && hint === "" && form.types.size > 0;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!complete || busy) return;
    if (webhook) {
      const patch = patchOf(webhook, form, offered);
      if (Object.keys(patch).length === 0) {
        onClose();
        return;
      }
      update.mutate(
        { id: webhook.id, patch },
        {
          onSuccess: () => {
            toast.success("Webhook saved");
            onClose();
          },
        },
      );
      return;
    }
    create.mutate(
      {
        name: form.name.trim(),
        url: form.url.trim(),
        event_types: offered.filter((t) => form.types.has(t)),
        project_id: projectIdOf(form.project),
      },
      { onSuccess: (w) => onCreated(w.name, w.secret) },
    );
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
        <form onSubmit={submit} className="flex min-w-0 flex-col gap-4">
          <DialogHeader>
            <DialogTitle>{webhook ? "Edit webhook" : "New webhook"}</DialogTitle>
            <DialogDescription>
              bedocu sends a request to this address when one of the picked events happens. It says
              what changed by number, never the title or text of a note.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-2">
            <Label htmlFor={`${id}-name`}>Name</Label>
            <Input
              id={`${id}-name`}
              maxLength={64}
              placeholder="What it is for, e.g. chat bot"
              autoFocus={!webhook}
              value={form.name}
              onChange={(e) => setForm({ ...form, name: e.target.value })}
            />
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor={`${id}-url`}>Address (URL)</Label>
            <Input
              id={`${id}-url`}
              type="url"
              inputMode="url"
              maxLength={2048}
              placeholder="https://example.com/hook"
              autoComplete="off"
              spellCheck={false}
              value={form.url}
              aria-invalid={hint !== "" || undefined}
              aria-describedby={`${id}-url-hint`}
              onChange={(e) => setForm({ ...form, url: e.target.value })}
            />
            <p
              id={`${id}-url-hint`}
              className={hint ? "text-destructive text-sm" : "text-muted-foreground text-xs"}
            >
              {hint ||
                (list.allow_private
                  ? "http:// and addresses in the server's own network are allowed here."
                  : "Only public https:// addresses; redirects are not followed.")}
            </p>
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor={`${id}-project`}>Project</Label>
            <Select value={form.project} onValueChange={(project) => setForm({ ...form, project })}>
              <SelectTrigger id={`${id}-project`} className="w-full min-w-0">
                <SelectValue />
              </SelectTrigger>
              <SelectContent className="max-w-[calc(100vw-2rem)]">
                <SelectItem value="all">
                  {scope === "admin" ? "Every project" : "Every project I can see"}
                </SelectItem>
                {formOf(webhook).project === "gone" && (
                  <SelectItem value="gone">A project that is gone (sends nothing)</SelectItem>
                )}
                {projects.map((p) => (
                  <SelectItem key={p.id} value={String(p.id)}>
                    {p.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <EventPicker
            offered={offered}
            picked={form.types}
            onChange={(types) => setForm({ ...form, types })}
          />
          <FormError
            error={webhook ? update.error : create.error}
            fallback="Could not save the webhook."
          />
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={!complete || busy}>
              {webhook ? (busy ? "Saving…" : "Save") : busy ? "Creating…" : "Create webhook"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** The offered events by area; an area's checkbox picks all of its events. */
function EventPicker({
  offered,
  picked,
  onChange,
}: {
  offered: string[];
  picked: ReadonlySet<string>;
  onChange: (picked: Set<string>) => void;
}) {
  return (
    <fieldset className="flex min-w-0 flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <legend className="float-left font-medium text-sm">
          Events{picked.size > 0 && ` (${picked.size})`}
        </legend>
        <span className="flex gap-1">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => onChange(new Set(offered))}
          >
            All
          </Button>
          <Button type="button" variant="ghost" size="sm" onClick={() => onChange(new Set())}>
            Clear
          </Button>
        </span>
      </div>
      {/* relative: Radix's hidden checkbox inputs are absolute and would stretch the dialog. */}
      <ul className="relative flex max-h-72 flex-col divide-y overflow-y-auto rounded-md border">
        {eventGroups(offered).map((g) => (
          <li key={g.label} className="flex flex-col gap-2 px-3 py-2">
            <Label className="text-sm">
              <Checkbox
                // Some of the area: a dash instead of the check mark.
                className="relative before:absolute before:inset-x-[3px] before:top-1/2 before:hidden before:h-0.5 before:-translate-y-1/2 before:bg-current data-[state=indeterminate]:before:block data-[state=indeterminate]:[&_svg]:hidden"
                checked={groupState(g.types, picked)}
                onCheckedChange={(on) => onChange(togglePicked(picked, g.types, on === true))}
              />
              {g.label}
            </Label>
            <ul className="grid gap-x-4 gap-y-1.5 pl-6 sm:grid-cols-2">
              {g.types.map((t) => (
                <li key={t}>
                  <Label className="items-start font-normal text-sm leading-snug" title={t}>
                    <Checkbox
                      checked={picked.has(t)}
                      onCheckedChange={(on) => onChange(togglePicked(picked, [t], on === true))}
                    />
                    {eventLabel(t)}
                  </Label>
                </li>
              ))}
            </ul>
          </li>
        ))}
      </ul>
    </fieldset>
  );
}
