import { FileArchiveIcon, PencilIcon, Trash2Icon, UploadIcon } from "lucide-react";
import { type FormEvent, useId, useRef, useState } from "react";
import { toast } from "sonner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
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
import { Skeleton } from "@/components/ui/skeleton";
import { useClientConfig } from "@/lib/api/config";
import {
  EMOJI_ACCEPT,
  EMOJI_NAME_RE,
  useAdminEmojis,
  useDeleteEmoji,
  useImportEmojis,
  useRenameEmoji,
  useUploadEmoji,
} from "@/lib/api/emojis";
import { apiErrorMessage } from "@/lib/api/errors";
import type { AdminEmoji, EmojiImportResult } from "@/lib/api/types";

/** A name for an emoji from its file name ("Party Parrot.gif" → "party_parrot"). */
function nameFromFile(file: string): string {
  return file
    .replace(/\.[^.]*$/, "")
    .toLowerCase()
    .replace(/[^a-z0-9_+-]+/g, "_")
    .replace(/^_+|_+$/g, "")
    .slice(0, 32);
}

/** "used in 3 notes", "unused". */
export function usageLabel(n: number): string {
  if (n === 0) return "unused";
  return n === 1 ? "used in 1 note" : `used in ${n} notes`;
}

/** Custom emojis (":name:" in notes): upload, import a zip, rename and delete. */
export function EmojisPanel() {
  const emojis = useAdminEmojis();
  const [confirm, setConfirm] = useState<AdminEmoji | null>(null);
  const [renaming, setRenaming] = useState<AdminEmoji | null>(null);
  const del = useDeleteEmoji();

  return (
    <Card>
      <CardContent className="flex flex-col gap-4">
        <div>
          <h2 className="font-semibold">Custom emojis</h2>
          <p className="text-muted-foreground text-sm">
            Write <code>:name:</code> in a note to show the image; the editor completes{" "}
            <code>:name</code>. Images are resized to 128×128 (animations are not kept).
          </p>
        </div>
        <UploadForm />
        <ImportForm />
        {emojis.isPending ? (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-10" />
            <Skeleton className="h-10" />
          </div>
        ) : emojis.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(emojis.error, "Could not load the emojis.")}
          </p>
        ) : emojis.data.length === 0 ? (
          <p className="py-6 text-center text-muted-foreground text-sm">No custom emojis yet.</p>
        ) : (
          <ul className="grid grid-cols-[repeat(auto-fill,minmax(12rem,1fr))] gap-2">
            {emojis.data.map((e) => (
              <li key={e.id} className="flex items-center gap-3 rounded-lg border px-3 py-2">
                <img src={e.url} alt="" className="size-8 shrink-0 object-contain" />
                <div className="flex min-w-0 flex-1 flex-col">
                  <code className="truncate text-sm" title={`:${e.name}:`}>
                    :{e.name}:
                  </code>
                  <span className="text-muted-foreground text-xs">{usageLabel(e.usage_count)}</span>
                </div>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={`Rename :${e.name}:`}
                  title="Rename"
                  onClick={() => setRenaming(e)}
                >
                  <PencilIcon />
                </Button>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={`Delete :${e.name}:`}
                  title="Delete"
                  onClick={() => setConfirm(e)}
                >
                  <Trash2Icon />
                </Button>
              </li>
            ))}
          </ul>
        )}

        <AlertDialog open={confirm !== null} onOpenChange={(o) => !o && setConfirm(null)}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>Delete :{confirm?.name}:?</AlertDialogTitle>
              <AlertDialogDescription>
                Notes that use it show the text <code>:{confirm?.name}:</code> instead
                {confirm && confirm.usage_count > 0 ? ` (${usageLabel(confirm.usage_count)})` : ""}.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Cancel</AlertDialogCancel>
              <AlertDialogAction
                variant="destructive"
                disabled={del.isPending}
                onClick={(ev) => {
                  ev.preventDefault();
                  const e = confirm;
                  if (!e) return;
                  del.mutate(e.id, {
                    onSuccess: () => toast.success(`Deleted :${e.name}:`),
                    onError: (err) =>
                      toast.error(apiErrorMessage(err, "Could not delete the emoji.")),
                    onSettled: () => setConfirm(null),
                  });
                }}
              >
                Delete
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>

        <Dialog open={renaming !== null} onOpenChange={(o) => !o && setRenaming(null)}>
          <DialogContent className="sm:max-w-sm">
            {renaming && <RenameForm emoji={renaming} onDone={() => setRenaming(null)} />}
          </DialogContent>
        </Dialog>
      </CardContent>
    </Card>
  );
}

function RenameForm({ emoji, onDone }: { emoji: AdminEmoji; onDone: () => void }) {
  const id = useId();
  const rename = useRenameEmoji();
  const [name, setName] = useState(emoji.name);
  const [error, setError] = useState("");

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!EMOJI_NAME_RE.test(name)) {
      setError("Use 1–32 lowercase letters, digits, _ + or - (not only digits).");
      return;
    }
    if (name === emoji.name) {
      onDone();
      return;
    }
    setError("");
    rename.mutate(
      { id: emoji.id, name },
      {
        onSuccess: (r) => {
          toast.success(`Renamed :${emoji.name}: to :${r.name}:`);
          onDone();
        },
        onError: (err) => setError(apiErrorMessage(err, "Could not rename the emoji.")),
      },
    );
  }

  return (
    <form onSubmit={submit} className="flex flex-col gap-4" noValidate>
      <DialogHeader>
        <DialogTitle>Rename :{emoji.name}:</DialogTitle>
        <DialogDescription>
          Notes are not changed: they keep the text <code>:{emoji.name}:</code>, which no longer
          shows the image
          {emoji.usage_count > 0 ? ` (${usageLabel(emoji.usage_count)})` : ""}.
        </DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-name`}>New name</Label>
        <Input
          id={`${id}-name`}
          value={name}
          onChange={(e) => setName(e.target.value.toLowerCase())}
          maxLength={32}
          autoComplete="off"
          aria-invalid={error !== "" || undefined}
        />
      </div>
      {error && (
        <p className="text-destructive text-sm" role="alert">
          {error}
        </p>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          Cancel
        </Button>
        <Button type="submit" disabled={rename.isPending}>
          {rename.isPending ? "Saving…" : "Rename"}
        </Button>
      </DialogFooter>
    </form>
  );
}

/** Imports every image of a zip, named after its file. */
function ImportForm() {
  const fileId = useId();
  const imp = useImportEmojis();
  const fileInput = useRef<HTMLInputElement>(null);
  const [result, setResult] = useState<EmojiImportResult | null>(null);

  return (
    <div className="flex flex-col gap-2 rounded-lg border p-3">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-end">
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <Label htmlFor={fileId}>Import a zip of images</Label>
          <Input
            id={fileId}
            ref={fileInput}
            type="file"
            accept=".zip,application/zip"
            disabled={imp.isPending}
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (!f) return;
              setResult(null);
              imp.mutate(f, {
                onSuccess: (r) => {
                  setResult(r);
                  toast.success(
                    `${r.created.length} ${r.created.length === 1 ? "emoji" : "emojis"} imported`,
                  );
                },
                onError: (err) => toast.error(apiErrorMessage(err, "Could not import the zip.")),
                onSettled: () => {
                  if (fileInput.current) fileInput.current.value = "";
                },
              });
            }}
          />
        </div>
        {imp.isPending && (
          <span className="flex items-center gap-1.5 text-muted-foreground text-sm">
            <FileArchiveIcon className="size-4" /> Importing…
          </span>
        )}
      </div>
      <p className="text-muted-foreground text-xs">
        Each PNG, JPEG, GIF or WebP becomes an emoji named after its file (
        <code>Party Parrot.gif</code> → <code>:party_parrot:</code>). Names already taken are
        skipped.
      </p>
      {result && (result.skipped.length > 0 || result.issues.length > 0) && (
        <ul className="flex flex-col gap-0.5 text-xs" role="status">
          {result.skipped.map((s) => (
            <li key={`s-${s.file}`} className="break-words text-muted-foreground">
              Skipped <code>{s.file}</code>: <code>:{s.name}:</code> exists
            </li>
          ))}
          {result.issues.map((i) => (
            <li key={`i-${i.file}`} className="break-words text-destructive">
              <code>{i.file}</code>: {i.error}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function UploadForm() {
  const nameId = useId();
  const fileId = useId();
  const maxKB = useClientConfig().data?.max_emoji_kb;
  const upload = useUploadEmoji();
  const fileInput = useRef<HTMLInputElement>(null);
  const [name, setName] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const [error, setError] = useState("");

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!EMOJI_NAME_RE.test(name)) {
      setError("Use 1–32 lowercase letters, digits, _ + or - (not only digits).");
      return;
    }
    if (!file) {
      setError("Choose an image.");
      return;
    }
    if (!EMOJI_ACCEPT.split(",").includes(file.type)) {
      setError("Use a PNG, JPEG, GIF or WebP image.");
      return;
    }
    if (maxKB && file.size > maxKB * 1024) {
      setError(`The image is larger than ${maxKB} KB.`);
      return;
    }
    setError("");
    upload.mutate(
      { name, file },
      {
        onSuccess: (created) => {
          toast.success(`Added :${created.name}:`);
          setName("");
          setFile(null);
          if (fileInput.current) fileInput.current.value = "";
        },
        onError: (err) => setError(apiErrorMessage(err, "Could not upload the emoji.")),
      },
    );
  }

  return (
    <form
      onSubmit={submit}
      className="flex flex-col gap-3 rounded-lg border p-3 sm:flex-row sm:items-end"
      noValidate
    >
      <div className="flex flex-col gap-1.5 sm:w-48">
        <Label htmlFor={nameId}>Name</Label>
        <Input
          id={nameId}
          value={name}
          onChange={(e) => setName(e.target.value.toLowerCase())}
          placeholder="party_parrot"
          maxLength={32}
          autoComplete="off"
          aria-invalid={error !== "" && !EMOJI_NAME_RE.test(name)}
        />
      </div>
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <Label htmlFor={fileId}>
          Image{maxKB ? <span className="text-muted-foreground"> (max {maxKB} KB)</span> : null}
        </Label>
        <Input
          id={fileId}
          ref={fileInput}
          type="file"
          accept={EMOJI_ACCEPT}
          onChange={(e) => {
            const f = e.target.files?.[0] ?? null;
            setFile(f);
            if (f && name === "") setName(nameFromFile(f.name));
          }}
        />
      </div>
      <Button type="submit" disabled={upload.isPending}>
        <UploadIcon /> {upload.isPending ? "Uploading…" : "Upload"}
      </Button>
      {error && (
        <p className="text-destructive text-sm sm:basis-full" role="alert">
          {error}
        </p>
      )}
    </form>
  );
}
