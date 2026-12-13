// Personal branding (v4.0.0): the user's logo, name and description, shown
// only to them (sidebar, tab title, favicon, Home). Rules: AGENTS.md →
// v4.0.0 decisions, "Personal branding".
import { ImageIcon, TrashIcon, UploadIcon } from "lucide-react";
import { type FormEvent, useId, useRef, useState } from "react";
import { toast } from "sonner";
import { Logo } from "@/components/logo";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { DEFAULT_WORKSPACE_NAME } from "@/features/theme/appearance";
import { useClientConfig } from "@/lib/api/config";
import { apiErrorMessage } from "@/lib/api/errors";
import { useDeleteMyLogo, useUpdatePreferences, useUploadMyLogo } from "@/lib/api/preferences";
import type { Preferences, PreferencesPatch } from "@/lib/api/types";
import { LOGO_ACCEPT } from "@/lib/api/workspace";

// Keep in sync with the Go limits (internal/prefs).
const MAX_NAME = 64;
const MAX_DESCRIPTION = 280;

const runes = (s: string) => [...s].length;

/** True when the effective logo is the user's own (not the workspace's). */
export const isOwnLogo = (url: string | null) => !!url && url.startsWith("/api/v1/me/logo");

export function BrandingFields({ prefs }: { prefs: Preferences }) {
  const config = useClientConfig().data;
  return (
    <>
      <LogoField url={prefs.brand_logo_url} maxKB={config?.max_logo_kb} />
      <IdentityForm
        key={`${prefs.brand_name}\n${prefs.brand_description}`}
        prefs={prefs}
        defaultName={config?.workspace.name || DEFAULT_WORKSPACE_NAME}
      />
    </>
  );
}

/** Name and description, saved together. */
function IdentityForm({ prefs, defaultName }: { prefs: Preferences; defaultName: string }) {
  const id = useId();
  const update = useUpdatePreferences();
  const [name, setName] = useState(prefs.brand_name);
  const [description, setDescription] = useState(prefs.brand_description);
  const nameLen = runes(name.trim());
  const descLen = runes(description.trim());
  const invalid = nameLen > MAX_NAME || descLen > MAX_DESCRIPTION;
  const dirty = name.trim() !== prefs.brand_name || description.trim() !== prefs.brand_description;

  function submit(e: FormEvent) {
    e.preventDefault();
    if (invalid || !dirty) return;
    const patch: PreferencesPatch = {};
    if (name.trim() !== prefs.brand_name) patch.brand_name = name.trim();
    if (description.trim() !== prefs.brand_description) {
      patch.brand_description = description.trim();
    }
    update.mutate(patch, {
      onSuccess: () => toast.success("Branding saved."),
      onError: (e) => toast.error(apiErrorMessage(e, "Could not save the branding.")),
    });
  }

  return (
    <form onSubmit={submit} className="flex flex-col gap-3 py-3" noValidate>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-name`}>Name</Label>
        <Input
          id={`${id}-name`}
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder={defaultName}
          autoComplete="off"
          aria-invalid={nameLen > MAX_NAME}
          aria-describedby={`${id}-name-hint`}
        />
        <p id={`${id}-name-hint`} className="text-muted-foreground text-xs">
          Shown in your sidebar and browser tab. Leave it empty for the workspace name. {nameLen}/
          {MAX_NAME}
        </p>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-desc`}>Description</Label>
        <Textarea
          id={`${id}-desc`}
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          rows={2}
          aria-invalid={descLen > MAX_DESCRIPTION}
          aria-describedby={`${id}-desc-hint`}
        />
        <p id={`${id}-desc-hint`} className="text-muted-foreground text-xs">
          Shown under the welcome line on Home. Leave it empty for the workspace description.{" "}
          {descLen}/{MAX_DESCRIPTION}
        </p>
      </div>
      {dirty && (
        <div className="flex gap-2">
          <Button type="submit" size="sm" disabled={invalid || update.isPending}>
            Save
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => {
              setName(prefs.brand_name);
              setDescription(prefs.brand_description);
            }}
          >
            Cancel
          </Button>
        </div>
      )}
    </form>
  );
}

function LogoField({ url, maxKB }: { url: string | null; maxKB: number | undefined }) {
  const upload = useUploadMyLogo();
  const remove = useDeleteMyLogo();
  const input = useRef<HTMLInputElement>(null);
  const busy = upload.isPending || remove.isPending;
  const own = isOwnLogo(url);
  const [failed, setFailed] = useState<string | null>(null);

  function pick(file: File | undefined) {
    if (input.current) input.current.value = "";
    if (!file) return;
    if (!LOGO_ACCEPT.split(",").includes(file.type)) {
      toast.error("Use a PNG, JPEG, WebP or GIF image.");
      return;
    }
    if (maxKB && file.size > maxKB * 1024) {
      toast.error(`The image is larger than ${maxKB} KB.`);
      return;
    }
    upload.mutate(file, {
      onSuccess: () => toast.success("Logo updated."),
      onError: (e) => toast.error(apiErrorMessage(e, "Could not upload the logo.")),
    });
  }

  return (
    <div className="flex flex-col gap-2 py-3 sm:flex-row sm:items-center sm:justify-between sm:gap-6">
      <div className="flex items-center gap-3">
        <div className="flex size-12 shrink-0 items-center justify-center overflow-hidden rounded-md border bg-muted/40">
          {url && failed !== url ? (
            <img
              src={url}
              alt="Your logo"
              className="size-full object-contain"
              onError={() => setFailed(url)}
            />
          ) : (
            <Logo className="size-8" />
          )}
        </div>
        <div className="flex flex-col gap-0.5">
          <span className="font-medium text-sm">Logo</span>
          <p className="text-muted-foreground text-xs">
            PNG, JPEG, WebP or GIF{maxKB ? `, up to ${maxKB} KB` : ""}. Also your favicon.
            {url && !own && " Now the workspace logo."}
          </p>
        </div>
      </div>
      <div className="flex shrink-0 gap-2">
        <input
          ref={input}
          type="file"
          accept={LOGO_ACCEPT}
          className="hidden"
          aria-label="Logo image"
          onChange={(e) => pick(e.target.files?.[0])}
        />
        <Button size="sm" variant="outline" disabled={busy} onClick={() => input.current?.click()}>
          {own ? <ImageIcon /> : <UploadIcon />}
          {upload.isPending ? "Uploading…" : own ? "Replace" : "Upload"}
        </Button>
        {own && (
          <Button
            size="sm"
            variant="ghost"
            disabled={busy}
            onClick={() =>
              remove.mutate(undefined, {
                onSuccess: () => toast.success("Logo removed."),
                onError: (e) => toast.error(apiErrorMessage(e, "Could not remove the logo.")),
              })
            }
          >
            <TrashIcon /> Remove
          </Button>
        )}
      </div>
    </div>
  );
}
