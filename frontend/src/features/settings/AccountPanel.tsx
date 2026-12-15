import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { DownloadIcon, Trash2Icon, UploadIcon } from "lucide-react";
import { type FormEvent, useId, useState } from "react";
import { toast } from "sonner";
import { Button, buttonVariants } from "@/components/ui/button";
import { Card, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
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
import { BACKUP_URL, useDeleteAccount, useImportBackup } from "@/lib/api/account";
import { useMe } from "@/lib/api/auth";
import { useClientConfig } from "@/lib/api/config";
import { queryKeys } from "@/lib/api/keys";
import type { ImportConflict, ImportResult } from "@/lib/api/types";
import { FormError } from "./FormError";

export function AccountPanel() {
  const [deleting, setDeleting] = useState(false);
  const [importing, setImporting] = useState(false);
  const isAdmin = useMe().data?.is_admin ?? false;
  return (
    <div className="flex flex-col gap-6">
      <Card>
        <CardHeader>
          <CardTitle>Backup</CardTitle>
          <CardDescription>
            Download a zip of every document you can read, with the attachments of those projects.
            The folders match the notes directory on the server (project/folder/note.md,
            project/_attachments/…), so image links keep working after you unzip it. Archived notes
            are not included.
          </CardDescription>
        </CardHeader>
        <CardFooter>
          {/* A plain link: the browser streams the download itself. */}
          <a href={BACKUP_URL} download className={buttonVariants({ variant: "outline" })}>
            <DownloadIcon /> Download backup
          </a>
        </CardFooter>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Import backup</CardTitle>
          <CardDescription>
            Restore a backup zip, from this server or another one. Each top-level folder goes into
            the project you can edit with the same folder name, or into a new project of your own.
            Attachments come along, so image links keep working.
          </CardDescription>
        </CardHeader>
        <CardFooter>
          <Button variant="outline" onClick={() => setImporting(true)}>
            <UploadIcon /> Import backup…
          </Button>
        </CardFooter>
      </Card>

      <Card className="border-destructive/40">
        <CardHeader>
          <CardTitle>Delete account</CardTitle>
          <CardDescription>
            Permanently deletes your account and signs you out everywhere. Projects you own move to
            an administrator; your documents stay and show “deleted user” as their author.
            {isAdmin && " The last active administrator can't delete their account."}
          </CardDescription>
        </CardHeader>
        <CardFooter>
          <Button variant="destructive" onClick={() => setDeleting(true)}>
            <Trash2Icon /> Delete account…
          </Button>
        </CardFooter>
      </Card>

      <Dialog open={importing} onOpenChange={setImporting}>
        <DialogContent className="sm:max-w-lg">
          {importing && <ImportBackupForm onClose={() => setImporting(false)} />}
        </DialogContent>
      </Dialog>

      <Dialog open={deleting} onOpenChange={setDeleting}>
        <DialogContent className="sm:max-w-md">
          {deleting && <DeleteAccountForm onCancel={() => setDeleting(false)} />}
        </DialogContent>
      </Dialog>
    </div>
  );
}

function DeleteAccountForm({ onCancel }: { onCancel: () => void }) {
  const id = useId();
  const [password, setPassword] = useState("");
  const del = useDeleteAccount();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const me = useMe().data;
  const username = me?.username ?? "";
  // An account without a password (email code / Google sign-up) confirms by
  // typing its username; the server then needs no password.
  const hasPassword = me?.has_password ?? true;
  const confirmed = hasPassword ? password !== "" : password === username;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!confirmed) return;
    del.mutate(hasPassword ? password : "", {
      onSuccess: () => {
        qc.clear();
        qc.setQueryData(queryKeys.me, null);
        toast.success("Your account was deleted.");
        void navigate({ to: "/login", search: {}, replace: true });
      },
    });
  };

  return (
    <form onSubmit={submit} className="flex flex-col gap-4">
      <DialogHeader>
        <DialogTitle>Delete your account?</DialogTitle>
        <DialogDescription>
          This can't be undone.{" "}
          {hasPassword ? "Enter your password to confirm." : "Type your username to confirm."}
        </DialogDescription>
      </DialogHeader>
      <input type="text" autoComplete="username" value={username} readOnly hidden />
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-password`}>{hasPassword ? "Password" : "Username"}</Label>
        <Input
          id={`${id}-password`}
          type={hasPassword ? "password" : "text"}
          autoComplete={hasPassword ? "current-password" : "off"}
          value={password}
          required
          autoFocus
          onChange={(e) => setPassword(e.target.value)}
        />
      </div>
      <FormError error={del.error} fallback="Could not delete the account." />
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" variant="destructive" disabled={!confirmed || del.isPending}>
          {del.isPending ? "Deleting…" : "Delete my account"}
        </Button>
      </DialogFooter>
    </form>
  );
}

const CONFLICT_OPTIONS: { value: ImportConflict; label: string; hint: string }[] = [
  { value: "skip", label: "Keep mine", hint: "Notes that already exist stay as they are." },
  {
    value: "overwrite",
    label: "Replace with the backup",
    hint: "Existing notes get the backup's content; the old text stays in their version history.",
  },
  {
    value: "copy",
    label: "Keep both",
    hint: "The backup's note is added next to yours under a numbered name.",
  },
];

function ImportBackupForm({ onClose }: { onClose: () => void }) {
  const id = useId();
  const [file, setFile] = useState<File | null>(null);
  const [conflict, setConflict] = useState<ImportConflict>("skip");
  const imp = useImportBackup();
  const maxMB = useClientConfig().data?.max_import_mb;
  const tooLarge = file != null && maxMB != null && file.size > maxMB * 1024 * 1024;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!file || tooLarge) return;
    imp.mutate(
      { file, conflict },
      {
        onSuccess: (r) => {
          if (r.failed === 0) toast.success("Backup imported.");
          else
            toast.warning(`Backup imported; ${r.failed} file${r.failed === 1 ? "" : "s"} skipped.`);
        },
      },
    );
  };

  if (imp.data) {
    return (
      <div className="flex flex-col gap-4">
        <DialogHeader>
          <DialogTitle>Backup imported</DialogTitle>
          <DialogDescription>{file?.name}</DialogDescription>
        </DialogHeader>
        <ImportSummary result={imp.data} />
        <DialogFooter>
          <Button onClick={onClose}>Close</Button>
        </DialogFooter>
      </div>
    );
  }

  const hint = CONFLICT_OPTIONS.find((o) => o.value === conflict)?.hint;
  return (
    <form onSubmit={submit} className="flex flex-col gap-4">
      <DialogHeader>
        <DialogTitle>Import a backup</DialogTitle>
        <DialogDescription>
          Choose a zip made with “Download backup”
          {maxMB != null && ` (up to ${maxMB} MB)`}. Only .md notes and files in _attachments
          folders are imported.
        </DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-file`}>Backup file</Label>
        <Input
          id={`${id}-file`}
          type="file"
          accept=".zip,application/zip"
          required
          onChange={(e) => setFile(e.target.files?.[0] ?? null)}
        />
        {tooLarge && (
          <p className="text-destructive text-sm" role="alert">
            The file is larger than {maxMB} MB.
          </p>
        )}
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-conflict`}>When a note already exists</Label>
        <Select value={conflict} onValueChange={(v) => setConflict(v as ImportConflict)}>
          <SelectTrigger id={`${id}-conflict`} className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {CONFLICT_OPTIONS.map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <p className="text-muted-foreground text-sm">{hint}</p>
      </div>
      <FormError error={imp.error} fallback="Could not import the backup." />
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose} disabled={imp.isPending}>
          Cancel
        </Button>
        <Button type="submit" disabled={!file || tooLarge || imp.isPending}>
          {imp.isPending ? "Importing…" : "Import"}
        </Button>
      </DialogFooter>
    </form>
  );
}

function ImportSummary({ result: r }: { result: ImportResult }) {
  const n = (count: number, word: string, many = `${word}s`) =>
    `${count} ${count === 1 ? word : many}`;
  const rows: [string, string][] = [
    [
      "Projects",
      [
        r.projects_created > 0 && `${r.projects_created} new`,
        r.projects_matched > 0 && `${r.projects_matched} existing`,
      ]
        .filter(Boolean)
        .join(", ") || "none",
    ],
    ...(r.collections_created > 0
      ? [["Collections", `${r.collections_created} new`] satisfies [string, string]]
      : []),
    [
      "Notes",
      [
        `${r.documents_created} added`,
        r.documents_updated > 0 && `${r.documents_updated} replaced`,
        r.documents_unchanged > 0 && `${r.documents_unchanged} already up to date`,
        r.documents_skipped > 0 && `${r.documents_skipped} kept (already exist)`,
      ]
        .filter(Boolean)
        .join(", "),
    ],
    [
      "Attachments",
      [
        `${r.attachments_created} added`,
        r.attachments_skipped > 0 && `${r.attachments_skipped} already present`,
      ]
        .filter(Boolean)
        .join(", "),
    ],
    ...(r.templates_created > 0
      ? [["Templates", `${r.templates_created} new`] satisfies [string, string]]
      : []),
  ];
  return (
    <div className="flex flex-col gap-3 text-sm">
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
        {rows.map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="text-muted-foreground">{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
      </dl>
      {r.failed > 0 && (
        <div className="flex flex-col gap-1">
          <p className="font-medium">{n(r.failed, "file")} not imported</p>
          <ul className="bg-muted max-h-48 overflow-auto rounded-md p-2 font-mono text-xs">
            {r.issues.map((i) => (
              <li key={i.path} className="break-all">
                {i.path} — <span className="text-muted-foreground">{i.reason}</span>
              </li>
            ))}
            {r.failed > r.issues.length && (
              <li className="text-muted-foreground">…and {r.failed - r.issues.length} more</li>
            )}
          </ul>
        </div>
      )}
    </div>
  );
}
