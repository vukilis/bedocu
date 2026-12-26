import { type FormEvent, useId, useState } from "react";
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
import { useCreateApiKey } from "@/lib/api/api-keys";
import type { ScopeInfo } from "@/lib/api/types";
import {
  allLevels,
  expiryAt,
  expiryOptions,
  resourceLabel,
  type ScopeLevel,
  scopesOf,
} from "./api-keys";
import { CopyButton } from "./CopyButton";
import { FormError } from "./FormError";

/** Name, expiry and scopes of a new key, then the key itself, shown once. */
export function ApiKeyCreateDialog({
  scopes,
  maxExpiryDays,
  onClose,
}: {
  scopes: ScopeInfo[];
  maxExpiryDays: number;
  onClose: () => void;
}) {
  const id = useId();
  const create = useCreateApiKey();
  const [name, setName] = useState("");
  const [expiry, setExpiry] = useState("90");
  const [levels, setLevels] = useState<Record<string, ScopeLevel>>({});
  const picked = scopesOf(scopes, levels);
  const key = create.data?.key;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    create.mutate({ name, scopes: picked, expires_at: expiryAt(expiry, Date.now()) });
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        // The key is shown once: no closing by a stray click outside.
        onInteractOutside={(e) => key && e.preventDefault()}
        className="max-h-[90dvh] overflow-y-auto sm:max-w-lg"
      >
        {key ? (
          <>
            <DialogHeader>
              <DialogTitle>Copy your API key</DialogTitle>
              <DialogDescription>
                It is shown only now. Keep it like a password: whoever has it can use bedocu as you,
                within the access you picked.
              </DialogDescription>
            </DialogHeader>
            <div className="flex items-center gap-1 rounded-md border bg-muted/40 py-1 pr-1 pl-3">
              <code className="min-w-0 flex-1 select-all break-all font-mono text-sm">{key}</code>
              <CopyButton text={key} label="Copy key" />
            </div>
            <DialogFooter>
              <Button type="button" onClick={onClose}>
                I've saved it
              </Button>
            </DialogFooter>
          </>
        ) : (
          <form onSubmit={submit} className="flex min-w-0 flex-col gap-4">
            <DialogHeader>
              <DialogTitle>New API key</DialogTitle>
              <DialogDescription>
                Pick only what the key needs. It never gets more access than you have, and it can't
                change your password, sign-in methods or anything in Admin.
              </DialogDescription>
            </DialogHeader>
            <div className="grid gap-4 sm:grid-cols-[1fr_10rem]">
              <div className="flex flex-col gap-2">
                <Label htmlFor={`${id}-name`}>Name</Label>
                <Input
                  id={`${id}-name`}
                  maxLength={64}
                  placeholder="What it is for, e.g. backup script"
                  autoFocus
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </div>
              <div className="flex flex-col gap-2">
                <Label htmlFor={`${id}-expiry`}>Expires after</Label>
                <Select value={expiry} onValueChange={setExpiry}>
                  <SelectTrigger id={`${id}-expiry`} className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {expiryOptions(maxExpiryDays).map((o) => (
                      <SelectItem key={o.value} value={o.value}>
                        {o.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>
            {expiry === "never" && (
              <p className="text-amber-700 text-sm dark:text-amber-400">
                A key without an expiry works until you revoke it, also if it leaks unnoticed.
              </p>
            )}
            <ScopePicker scopes={scopes} levels={levels} onChange={setLevels} />
            <FormError error={create.error} fallback="Could not create the key." />
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>
                Cancel
              </Button>
              <Button
                type="submit"
                disabled={name.trim() === "" || picked.length === 0 || create.isPending}
              >
                {create.isPending ? "Creating…" : "Create key"}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

/** One row per resource with Read and Write; write includes read. */
function ScopePicker({
  scopes,
  levels,
  onChange,
}: {
  scopes: ScopeInfo[];
  levels: Record<string, ScopeLevel>;
  onChange: (levels: Record<string, ScopeLevel>) => void;
}) {
  const set = (resource: string, level: ScopeLevel) => onChange({ ...levels, [resource]: level });
  return (
    <fieldset className="flex min-w-0 flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <legend className="float-left font-medium text-sm">Access</legend>
        <span className="flex gap-1">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => onChange(allLevels(scopes, "read"))}
          >
            Read all
          </Button>
          <Button type="button" variant="ghost" size="sm" onClick={() => onChange({})}>
            Clear
          </Button>
        </span>
      </div>
      {/* relative: Radix's hidden checkbox inputs are absolute and would stretch the dialog. */}
      <ul className="relative flex max-h-72 flex-col divide-y overflow-y-auto rounded-md border">
        {scopes.map(({ resource, write }) => {
          const { label, hint } = resourceLabel(resource);
          const level = levels[resource] ?? "none";
          return (
            <li key={resource} className="flex items-center gap-3 px-3 py-2">
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="text-sm">{label}</span>
                <span className="text-muted-foreground text-xs">{hint}</span>
              </span>
              <Label className="font-normal text-sm">
                <Checkbox
                  aria-label={`${label}: read`}
                  checked={level !== "none"}
                  // Write includes read, so read can't be taken away alone.
                  disabled={level === "write"}
                  onCheckedChange={(on) => set(resource, on === true ? "read" : "none")}
                />
                Read
              </Label>
              <Label className={`font-normal text-sm ${write ? "" : "invisible"}`}>
                <Checkbox
                  aria-label={`${label}: write`}
                  checked={level === "write"}
                  disabled={!write}
                  onCheckedChange={(on) => set(resource, on === true ? "write" : "read")}
                />
                Write
              </Label>
            </li>
          );
        })}
      </ul>
    </fieldset>
  );
}
