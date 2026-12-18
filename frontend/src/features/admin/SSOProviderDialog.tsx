// Add / edit an SSO provider (decided 2026-12-13, Memos-style). Loaded lazily
// from Admin → Authentication. A new provider starts with a template picker
// that prefills endpoints, scopes and field mapping; the templates come from
// the provider list's answer (decided 2026-12-15). Only GUI providers are
// edited here: env providers are read-only.
import { CheckIcon } from "lucide-react";
import { type ComponentProps, type FormEvent, type ReactNode, useId, useState } from "react";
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
import { Switch } from "@/components/ui/switch";
import { ProviderIcon } from "@/features/auth/provider-icons";
import {
  useCreateSSOProvider,
  useDiscoverSSOProvider,
  useUpdateSSOProvider,
} from "@/lib/api/admin";
import { isApiError } from "@/lib/api/client";
import type { AdminSSOProvider, SSOTemplate, SSOTemplateInfo } from "@/lib/api/types";
import { RedirectUrl } from "./redirect-url";
import {
  applyDiscovery,
  endpointUrlError,
  formBody,
  providerForm,
  type SSOFormErrors,
  type SSOFormValues,
  serverErrorField,
  switchTemplate,
  templateDef,
  templateForm,
  validateSSOForm,
} from "./sso-templates";

type Step = "template" | "form" | "saved";

export default function SSOProviderDialog({
  open,
  onOpenChange,
  provider,
  secretKeyConfigured,
  templates,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** null = add a provider. */
  provider: AdminSSOProvider | null;
  secretKeyConfigured: boolean;
  /** The server's templates (GET /api/v1/admin/auth/providers). */
  templates: readonly SSOTemplateInfo[];
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        {/* Remount per open/provider so the form starts fresh. */}
        {open && (
          <ProviderForm
            key={provider?.id ?? "new"}
            provider={provider}
            secretKeyConfigured={secretKeyConfigured}
            templates={templates}
            onClose={() => onOpenChange(false)}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

function ProviderForm({
  provider,
  secretKeyConfigured,
  templates,
  onClose,
}: {
  provider: AdminSSOProvider | null;
  secretKeyConfigured: boolean;
  templates: readonly SSOTemplateInfo[];
  onClose: () => void;
}) {
  const id = useId();
  const editing = provider !== null;
  const [step, setStep] = useState<Step>(editing ? "form" : "template");
  const [values, setValues] = useState<SSOFormValues>(() =>
    provider ? providerForm(provider) : templateForm(templates, templates[0]?.id ?? "github"),
  );
  const [errors, setErrors] = useState<SSOFormErrors>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [saved, setSaved] = useState<AdminSSOProvider | null>(null);
  // OpenID Connect issuer (oidc template): only used to discover the
  // endpoints, never stored.
  const [issuer, setIssuer] = useState("");
  const [issuerError, setIssuerError] = useState<string | null>(null);
  const create = useCreateSSOProvider();
  const update = useUpdateSSOProvider();
  const discover = useDiscoverSSOProvider();
  const pending = create.isPending || update.isPending;
  const hasSecret = provider?.has_secret ?? false;

  const set = <K extends keyof SSOFormValues>(key: K, value: SSOFormValues[K]) => {
    setValues((v) => ({ ...v, [key]: value }));
    setErrors((e) => (e[key] ? { ...e, [key]: undefined } : e));
  };

  const pickTemplate = (t: SSOTemplate) => {
    setValues((v) => switchTemplate(templates, v, t));
    setErrors({});
  };

  function runDiscovery() {
    const err = endpointUrlError(issuer);
    setIssuerError(err);
    if (err) return;
    discover.mutate(issuer.trim(), {
      onSuccess: (d) => {
        setValues((v) => applyDiscovery(v, d));
        setErrors((e) => ({
          ...e,
          auth_url: undefined,
          token_url: undefined,
          userinfo_url: undefined,
        }));
        toast.success("Endpoints discovered");
      },
      onError: (e) =>
        setIssuerError(
          isApiError(e)
            ? serverErrorField(e.code, e.message).message
            : "Could not reach the server.",
        ),
    });
  }

  function onError(err: unknown) {
    if (!isApiError(err)) {
      setFormError("Could not save the provider.");
      return;
    }
    const { field, message } = serverErrorField(err.code, err.message);
    if (field) setErrors((e) => ({ ...e, [field]: message }));
    else setFormError(message);
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    setFormError(null);
    const errs = validateSSOForm(values, hasSecret);
    setErrors(errs);
    if (Object.keys(errs).length > 0) return;
    const body = formBody(values);
    if (provider) {
      update.mutate(
        { id: provider.id, ...body },
        {
          onSuccess: (p) => {
            toast.success(`${p.name} saved`);
            onClose();
          },
          onError,
        },
      );
    } else {
      create.mutate(body, {
        onSuccess: (p) => {
          setSaved(p);
          setStep("saved");
        },
        onError,
      });
    }
  }

  if (step === "saved" && saved) {
    return (
      <>
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <CheckIcon className="size-5 text-emerald-600" aria-hidden /> {saved.name} added
          </DialogTitle>
          <DialogDescription>
            Register this redirect URL (callback URL) in the provider's OAuth application. Users see
            “Continue with {saved.name}” on the login page while the provider is enabled.
          </DialogDescription>
        </DialogHeader>
        <RedirectUrl url={saved.redirect_url} />
        <DialogFooter>
          <Button type="button" onClick={onClose}>
            Done
          </Button>
        </DialogFooter>
      </>
    );
  }

  if (step === "template") {
    return (
      <>
        <DialogHeader>
          <DialogTitle>Add SSO provider</DialogTitle>
          <DialogDescription>
            Pick a template. It fills in the endpoints and field mapping; you can change them in the
            next step.
          </DialogDescription>
        </DialogHeader>
        <TemplatePicker
          templates={templates}
          value={values.template}
          onChange={pickTemplate}
          onPick={() => setStep("form")}
        />
        <DialogFooter>
          <Button type="button" variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button type="button" onClick={() => setStep("form")}>
            Continue
          </Button>
        </DialogFooter>
      </>
    );
  }

  const def = templateDef(templates, values.template);
  const field = (
    key: keyof SSOFormValues,
    label: string,
    input: Partial<ComponentProps<typeof Input>> = {},
    hint?: ReactNode,
  ) => (
    <Field id={`${id}-${key}`} label={label} error={errors[key]} hint={hint}>
      <Input
        id={`${id}-${key}`}
        value={String(values[key])}
        onChange={(e) => set(key, e.target.value)}
        aria-invalid={errors[key] ? true : undefined}
        autoComplete="off"
        spellCheck={false}
        {...input}
      />
    </Field>
  );

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-5">
      <DialogHeader>
        <DialogTitle className="flex items-center gap-2">
          <ProviderIcon template={values.template} className="size-5" />
          {editing ? `Edit ${provider.name}` : `Add ${def.label} provider`}
        </DialogTitle>
        <DialogDescription>{def.hint}</DialogDescription>
      </DialogHeader>

      {!editing && (
        <div className="flex flex-col gap-2">
          <span className="font-medium text-sm">Template</span>
          <TemplatePicker
            templates={templates}
            value={values.template}
            onChange={pickTemplate}
            compact
          />
        </div>
      )}

      {editing && (
        <div className="flex flex-col gap-1">
          <span className="text-muted-foreground text-xs">
            Redirect URL (register it at the provider)
          </span>
          <RedirectUrl url={provider.redirect_url} />
        </div>
      )}

      <div className="grid gap-4 sm:grid-cols-2">
        <div className="sm:col-span-2">
          {field("name", "Name", { maxLength: 64, autoFocus: true }, "Shown on the login button.")}
        </div>
        {field("client_id", "Client ID")}
        <Field
          id={`${id}-client_secret`}
          label="Client secret"
          error={errors.client_secret}
          hint={
            !secretKeyConfigured
              ? "Set BEDOCU_SECRET_KEY to store a secret."
              : hasSecret
                ? "Leave empty to keep the stored secret."
                : undefined
          }
        >
          <Input
            id={`${id}-client_secret`}
            type="password"
            value={values.client_secret}
            placeholder={hasSecret ? "Unchanged" : undefined}
            onChange={(e) => set("client_secret", e.target.value)}
            aria-invalid={errors.client_secret ? true : undefined}
            autoComplete="new-password"
            disabled={!secretKeyConfigured}
          />
        </Field>
      </div>

      <Section title="Endpoints">
        <div className="grid gap-4">
          {values.template === "oidc" && (
            <Field
              id={`${id}-issuer`}
              label="Issuer URL"
              error={issuerError ?? undefined}
              hint="Discover reads its /.well-known/openid-configuration and fills the URLs below. The issuer itself is not stored."
            >
              <div className="flex gap-2">
                <Input
                  id={`${id}-issuer`}
                  type="url"
                  inputMode="url"
                  value={issuer}
                  placeholder="https://id.example.com/realms/main"
                  onChange={(e) => {
                    setIssuer(e.target.value);
                    setIssuerError(null);
                  }}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      e.preventDefault();
                      runDiscovery();
                    }
                  }}
                  aria-invalid={issuerError ? true : undefined}
                  autoComplete="off"
                  spellCheck={false}
                />
                <Button
                  type="button"
                  variant="outline"
                  onClick={runDiscovery}
                  disabled={discover.isPending}
                >
                  {discover.isPending ? "Discovering…" : "Discover"}
                </Button>
              </div>
            </Field>
          )}
          {field("auth_url", "Authorization URL", { type: "url", inputMode: "url" })}
          {field("token_url", "Token URL", { type: "url", inputMode: "url" })}
          {field("userinfo_url", "User info URL", { type: "url", inputMode: "url" })}
          {field("scopes", "Scopes", {}, "Separated by spaces.")}
        </div>
      </Section>

      <Section
        title="Field mapping"
        description="Top-level keys of the user info answer that hold each value."
      >
        <div className="grid gap-4 sm:grid-cols-2">
          {field("field_subject", "Identifier (subject)", {}, "A stable, unique user id.")}
          {field("field_username", "Username")}
          {field("field_email", "Email")}
          {field("field_display_name", "Display name")}
          {field(
            "field_email_verified",
            "Email verified",
            {},
            "Empty = decided by the checkbox below.",
          )}
        </div>
        <div className="flex items-start gap-2">
          <Checkbox
            id={`${id}-trust`}
            checked={values.trust_email}
            onCheckedChange={(c) => set("trust_email", c === true)}
            className="mt-0.5"
          />
          <div className="flex flex-col gap-0.5">
            <Label htmlFor={`${id}-trust`}>Trust the provider's email as verified</Label>
            <span className="text-muted-foreground text-xs">
              Lets a sign-in match an existing account by its verified email. Only for providers
              that verify addresses themselves.
            </span>
          </div>
        </div>
      </Section>

      <Section
        title="Group mapping"
        description="Optional. Leave empty to manage groups and admins only in bedocu."
      >
        <div className="grid gap-4 sm:grid-cols-2">
          {field(
            "field_groups",
            "Groups field",
            { placeholder: "groups" },
            "User info key with the user's groups; bedocu groups with the same name are synced on every sign-in.",
          )}
          {field(
            "admin_group",
            "Admin group",
            { placeholder: "bedocu-admins" },
            "Members get the admin role; leaving the group removes it again.",
          )}
        </div>
      </Section>

      <div className="flex items-center gap-3">
        <Switch
          id={`${id}-enabled`}
          checked={values.enabled}
          onCheckedChange={(c) => set("enabled", c)}
        />
        <Label htmlFor={`${id}-enabled`}>Enabled (offered on the login page)</Label>
      </div>

      {formError && (
        <p className="text-destructive text-sm" role="alert">
          {formError}
        </p>
      )}

      <DialogFooter>
        {!editing && (
          <Button
            type="button"
            variant="ghost"
            className="sm:mr-auto"
            onClick={() => setStep("template")}
          >
            Back
          </Button>
        )}
        <Button type="button" variant="ghost" onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" disabled={pending}>
          {pending ? "Saving…" : editing ? "Save" : "Add provider"}
        </Button>
      </DialogFooter>
    </form>
  );
}

function TemplatePicker({
  templates,
  value,
  onChange,
  onPick,
  compact = false,
}: {
  templates: readonly SSOTemplateInfo[];
  value: SSOTemplate;
  onChange: (t: SSOTemplate) => void;
  /** Double click / Enter on a card goes on to the form. */
  onPick?: () => void;
  compact?: boolean;
}) {
  return (
    <fieldset
      className={compact ? "grid grid-cols-2 gap-2 sm:grid-cols-5" : "grid gap-2 sm:grid-cols-2"}
    >
      <legend className="sr-only">Template</legend>
      {templates.map((t) => {
        const checked = t.id === value;
        return (
          <button
            key={t.id}
            type="button"
            aria-pressed={checked}
            onClick={() => onChange(t.id)}
            onDoubleClick={onPick}
            className={`flex items-start gap-3 rounded-lg border p-3 text-left transition-colors hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring ${
              checked ? "border-primary bg-primary/5" : ""
            } ${compact ? "items-center p-2" : ""}`}
          >
            <ProviderIcon template={t.id} className={compact ? "size-4" : "mt-0.5 size-5"} />
            <span className="flex min-w-0 flex-col">
              <span className="font-medium text-sm">{t.label}</span>
              {!compact && <span className="text-muted-foreground text-xs">{t.hint}</span>}
            </span>
          </button>
        );
      })}
    </fieldset>
  );
}

function Section({
  title,
  description,
  children,
}: {
  title: string;
  description?: string;
  children: ReactNode;
}) {
  return (
    <fieldset className="flex flex-col gap-3 rounded-lg border p-4">
      <legend className="px-1 font-medium text-sm">{title}</legend>
      {description && <p className="-mt-1 text-muted-foreground text-xs">{description}</p>}
      {children}
    </fieldset>
  );
}

function Field({
  id,
  label,
  error,
  hint,
  children,
}: {
  id: string;
  label: string;
  error?: string;
  hint?: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
      {error ? (
        <p className="text-destructive text-xs" role="alert">
          {error}
        </p>
      ) : (
        hint && <p className="text-muted-foreground text-xs">{hint}</p>
      )}
    </div>
  );
}
