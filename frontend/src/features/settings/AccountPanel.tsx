import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { DownloadIcon, Trash2Icon } from "lucide-react";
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
import { BACKUP_URL, useDeleteAccount } from "@/lib/api/account";
import { useMe } from "@/lib/api/auth";
import { queryKeys } from "@/lib/api/keys";
import { FormError } from "./ProfilePanel";

export function AccountPanel() {
  const [deleting, setDeleting] = useState(false);
  const isAdmin = useMe().data?.is_admin ?? false;
  return (
    <div className="flex flex-col gap-6">
      <Card>
        <CardHeader>
          <CardTitle>Backup</CardTitle>
          <CardDescription>
            Download a zip of every document you can read, with the attachments of those categories.
            The folders match the notes directory on the server (category/folder/note.md,
            category/_attachments/…), so image links keep working after you unzip it. Archived notes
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

      <Card className="border-destructive/40">
        <CardHeader>
          <CardTitle>Delete account</CardTitle>
          <CardDescription>
            Permanently deletes your account and signs you out everywhere. Categories you own move
            to an administrator; your documents stay and show “deleted user” as their author.
            {isAdmin && " The last active administrator can't delete their account."}
          </CardDescription>
        </CardHeader>
        <CardFooter>
          <Button variant="destructive" onClick={() => setDeleting(true)}>
            <Trash2Icon /> Delete account…
          </Button>
        </CardFooter>
      </Card>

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
  const username = useMe().data?.username ?? "";

  const submit = (e: FormEvent) => {
    e.preventDefault();
    del.mutate(password, {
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
        <DialogDescription>This can't be undone. Enter your password to confirm.</DialogDescription>
      </DialogHeader>
      <input type="text" autoComplete="username" value={username} readOnly hidden />
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-password`}>Password</Label>
        <Input
          id={`${id}-password`}
          type="password"
          autoComplete="current-password"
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
        <Button type="submit" variant="destructive" disabled={!password || del.isPending}>
          {del.isPending ? "Deleting…" : "Delete my account"}
        </Button>
      </DialogFooter>
    </form>
  );
}
