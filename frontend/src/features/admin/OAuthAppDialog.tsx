import { ImageIcon, TrashIcon, UploadIcon } from "lucide-react";
import { type FormEvent, useId, useRef, useState } from "react";
import { toast } from "sonner";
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
import { Textarea } from "@/components/ui/textarea";
import { AppLogo } from "@/features/oauth/AppLogo";
import { CopyButton } from "@/features/settings/CopyButton";
import { FormError } from "@/features/settings/FormError";
import { LOGO_ACCEPT } from "@/lib/api/branding";
import { useClientConfig } from "@/lib/api/config";
import { apiErrorMessage } from "@/lib/api/errors";
import { useCreateOAuthApp, useSetOAuthAppLogo, useUpdateOAuthApp } from "@/lib/api/oauth-apps";
import type { OAuthAppListItem, OAuthAppWithSecret } from "@/lib/api/types";
import { redirectUriLines, redirectUriProblem } from "./oauth-app-form";

/** Registers an app (app = null) or edits one: name, redirect URIs and logo. */
export function OAuthAppDialog({
  app,
  onClose,
  onCreated,
}: {
  app: OAuthAppListItem | null;
  onClose: () => void;
  onCreated: (app: OAuthAppWithSecret) => void;
}) {
  const id = useId();
  const create = useCreateOAuthApp();
  const update = useUpdateOAuthApp();
  const logo = useSetOAuthAppLogo();
  const [name, setName] = useState(app?.name ?? "");
  const [uris, setUris] = useState(app?.redirect_uris.join("\n") ?? "");
  // undefined = as it is, null = remove, else the new image.
  const [file, setFile] = useState<File | null | undefined>(undefined);
  const lines = redirectUriLines(uris);
  // Not while an address is still being typed.
  const [checked, setChecked] = useState(false);
  const problem = checked ? redirectUriProblem(lines) : null;
  const pending = create.isPending || update.isPending || logo.isPending;

  // The app is saved by then; a logo that fails is only a missing picture.
  const saveLogo = async (appId: number) => {
    if (file === undefined) return;
    await logo
      .mutateAsync({ id: appId, file })
      .catch((e) => toast.error(apiErrorMessage(e, "Could not save the logo.")));
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setChecked(true);
    if (redirectUriProblem(lines)) return;
    const req = { name, redirect_uris: lines };
    if (app) {
      update.mutate(
        { id: app.id, ...req },
        {
          onSuccess: async () => {
            await saveLogo(app.id);
            onClose();
          },
        },
      );
    } else {
      create.mutate(req, {
        onSuccess: async (created) => {
          await saveLogo(created.id);
          onCreated(created);
        },
      });
    }
  };

  return (
    <Dialog open onOpenChange={(open) => !open && !pending && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
        <form onSubmit={submit} className="flex min-w-0 flex-col gap-4">
          <DialogHeader>
            <DialogTitle>{app ? `Edit “${app.name}”` : "Register an application"}</DialogTitle>
            <DialogDescription>
              Users see the name and the logo when the application asks for access. Register only
              applications you trust.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-2">
            <Label htmlFor={`${id}-name`}>Name</Label>
            <Input
              id={`${id}-name`}
              maxLength={64}
              autoFocus={!app}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor={`${id}-uris`}>Redirect URIs, one per line</Label>
            <Textarea
              id={`${id}-uris`}
              rows={3}
              spellCheck={false}
              autoCapitalize="none"
              className="break-all font-mono text-sm"
              placeholder="https://app.example.com/oauth/callback"
              aria-describedby={`${id}-uris-hint`}
              value={uris}
              onChange={(e) => {
                setUris(e.target.value);
                setChecked(false);
              }}
              onBlur={() => setChecked(true)}
            />
            <p id={`${id}-uris-hint`} className="text-muted-foreground text-xs">
              Where the application takes users back. It must send exactly the same address.{" "}
              <code>https://</code> only, or <code>http://</code> for <code>localhost</code>.
            </p>
            {problem && (
              <p className="text-destructive text-sm" role="alert">
                {problem}
              </p>
            )}
          </div>
          <LogoField url={app?.logo_url ?? null} file={file} onChange={setFile} />
          <FormError
            error={create.error ?? update.error}
            fallback="Could not save the application."
          />
          <DialogFooter>
            <Button type="button" variant="outline" disabled={pending} onClick={onClose}>
              Cancel
            </Button>
            <Button
              type="submit"
              disabled={pending || name.trim() === "" || lines.length === 0 || problem !== null}
            >
              {pending ? "Saving…" : app ? "Save" : "Register"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** Picks a logo; it is uploaded when the form is saved. */
function LogoField({
  url,
  file,
  onChange,
}: {
  url: string | null;
  file: File | null | undefined;
  onChange: (file: File | null | undefined) => void;
}) {
  const maxKB = useClientConfig().data?.max_logo_kb;
  const input = useRef<HTMLInputElement>(null);
  const [preview, setPreview] = useState<string | null>(null);
  const shown = file === undefined ? url : file ? preview : null;

  function pick(picked: File | undefined) {
    if (input.current) input.current.value = "";
    if (!picked) return;
    if (!LOGO_ACCEPT.split(",").includes(picked.type)) {
      toast.error("Use a PNG, JPEG, WebP or GIF image.");
      return;
    }
    if (maxKB && picked.size > maxKB * 1024) {
      toast.error(`The image is larger than ${maxKB} KB.`);
      return;
    }
    // A data URL, unlike a blob: one, needs no cleanup.
    const reader = new FileReader();
    reader.onload = () => setPreview(typeof reader.result === "string" ? reader.result : null);
    reader.readAsDataURL(picked);
    onChange(picked);
  }

  return (
    <div className="flex items-center gap-3">
      <AppLogo url={shown} className="size-12" />
      <div className="flex min-w-0 flex-1 flex-col">
        <span className="font-medium text-sm">Logo</span>
        <span className="text-muted-foreground text-xs">
          Optional. PNG, JPEG, WebP or GIF{maxKB ? `, up to ${maxKB} KB` : ""}.
        </span>
      </div>
      <input
        ref={input}
        type="file"
        accept={LOGO_ACCEPT}
        className="hidden"
        aria-label="Logo image"
        onChange={(e) => pick(e.target.files?.[0])}
      />
      <Button type="button" size="sm" variant="outline" onClick={() => input.current?.click()}>
        {shown ? <ImageIcon /> : <UploadIcon />}
        {shown ? "Replace" : "Choose"}
      </Button>
      {shown && (
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          aria-label="Remove the logo"
          title="Remove the logo"
          onClick={() => onChange(url ? null : undefined)}
        >
          <TrashIcon />
        </Button>
      )}
    </div>
  );
}

/** The client ID and secret after a registration or a rotation, shown once. */
export function OAuthSecretDialog({
  app,
  onClose,
}: {
  app: OAuthAppWithSecret;
  onClose: () => void;
}) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        // Shown once: no closing by a stray click outside.
        onInteractOutside={(e) => e.preventDefault()}
        className="sm:max-w-lg"
      >
        <DialogHeader>
          <DialogTitle>Copy the client secret</DialogTitle>
          <DialogDescription>
            Put both values into the settings of “{app.name}”. The secret is shown only now. Keep it
            like a password.
          </DialogDescription>
        </DialogHeader>
        <Value label="Client ID" value={app.client_id} />
        <Value label="Client secret" value={app.client_secret} />
        <DialogFooter>
          <Button type="button" onClick={onClose}>
            I've saved it
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function Value({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <span className="font-medium text-sm">{label}</span>
      <div className="flex items-center gap-1 rounded-md border bg-muted/40 py-1 pr-1 pl-3">
        <code className="min-w-0 flex-1 select-all break-all font-mono text-sm">{value}</code>
        <CopyButton text={value} label={`Copy ${label.toLowerCase()}`} />
      </div>
    </div>
  );
}
