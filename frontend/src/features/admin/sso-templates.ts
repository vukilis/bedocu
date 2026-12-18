// SSO provider form helpers (decided 2026-12-13, Memos-style). The templates
// that prefill the form come from the server (decided 2026-12-15: Go's
// internal/ssotemplates is their single source, sent with the provider list
// as `templates`), so every helper here takes that list as a parameter. The
// server stores the resolved values plus the template id.
import type {
  AdminSSOProvider,
  AdminSSOProviderInput,
  ProviderDiscovery,
  SSOTemplate,
  SSOTemplateInfo,
} from "@/lib/api/types";

/** Everything the provider form edits. */
export interface SSOFormValues {
  name: string;
  template: SSOTemplate;
  client_id: string;
  /** Empty on edit = keep the stored secret. */
  client_secret: string;
  auth_url: string;
  token_url: string;
  userinfo_url: string;
  scopes: string;
  field_subject: string;
  field_username: string;
  field_email: string;
  field_display_name: string;
  field_email_verified: string;
  /** Userinfo key with the user's groups ("" = no group sync). */
  field_groups: string;
  /** Claimed group whose members get the admin role ("" = off). */
  admin_group: string;
  trust_email: boolean;
  enabled: boolean;
}

/** A template as the server sends it (GET /api/v1/admin/auth/providers `templates`). */
export type SSOTemplateDef = SSOTemplateInfo;

/** Stand-in for a template the list doesn't have (not loaded yet, or unknown): nothing prefilled. */
function blankTemplate(id: SSOTemplate): SSOTemplateDef {
  return {
    id,
    label: id === "oidc" ? "OpenID Connect" : id.charAt(0).toUpperCase() + id.slice(1),
    hint: "",
    values: {
      auth_url: "",
      token_url: "",
      userinfo_url: "",
      scopes: "",
      field_subject: "",
      field_username: "",
      field_email: "",
      field_display_name: "",
      field_email_verified: "",
      trust_email: false,
    },
  };
}

/** The template with this id from the server's list (a blank stand-in when it isn't there). */
export function templateDef(templates: readonly SSOTemplateDef[], id: SSOTemplate): SSOTemplateDef {
  return templates.find((t) => t.id === id) ?? blankTemplate(id);
}

/** Templates whose provider has no natural name: the admin names it (after their IdP). */
const UNNAMED_TEMPLATES: readonly SSOTemplate[] = ["oidc", "custom"];

/** A new provider's form, prefilled from a template (named after it, except OIDC and Custom). */
export function templateForm(
  templates: readonly SSOTemplateDef[],
  template: SSOTemplate,
): SSOFormValues {
  const def = templateDef(templates, template);
  return {
    name: UNNAMED_TEMPLATES.includes(template) ? "" : def.label,
    template,
    client_id: "",
    client_secret: "",
    ...def.values,
    // Templates leave group mapping off.
    field_groups: "",
    admin_group: "",
    enabled: true,
  };
}

/**
 * Switches a new provider's template: endpoints, scopes and mapping are
 * prefilled again; the credentials and Enabled stay. The name follows the
 * template while it is still the previous template's default.
 */
export function switchTemplate(
  templates: readonly SSOTemplateDef[],
  form: SSOFormValues,
  template: SSOTemplate,
): SSOFormValues {
  const next = templateForm(templates, template);
  const nameIsDefault =
    form.name.trim() === "" || form.name === templateForm(templates, form.template).name;
  return {
    ...next,
    name: nameIsDefault ? next.name : form.name,
    client_id: form.client_id,
    client_secret: form.client_secret,
    field_groups: form.field_groups,
    admin_group: form.admin_group,
    enabled: form.enabled,
  };
}

/** The env var prefix of an env-declared provider: `BEDOCU_SSO_<KEY>_`. */
export function envVarPrefix(key: string): string {
  return `BEDOCU_SSO_${key.toUpperCase()}_`;
}

/** An existing provider's form (the secret is never sent back: empty = keep). */
export function providerForm(p: AdminSSOProvider): SSOFormValues {
  return {
    name: p.name,
    template: p.template,
    client_id: p.client_id,
    client_secret: "",
    auth_url: p.auth_url,
    token_url: p.token_url,
    userinfo_url: p.userinfo_url,
    scopes: p.scopes,
    field_subject: p.field_subject,
    field_username: p.field_username,
    field_email: p.field_email,
    field_display_name: p.field_display_name,
    field_email_verified: p.field_email_verified,
    field_groups: p.field_groups,
    admin_group: p.admin_group,
    trust_email: p.trust_email,
    enabled: p.enabled,
  };
}

/**
 * The POST / PATCH body: text trimmed, scopes on single spaces, and the
 * secret left out when it is empty (PATCH keeps the stored one).
 */
export function formBody(v: SSOFormValues): AdminSSOProviderInput {
  const body: AdminSSOProviderInput = {
    name: v.name.trim(),
    template: v.template,
    client_id: v.client_id.trim(),
    auth_url: v.auth_url.trim(),
    token_url: v.token_url.trim(),
    userinfo_url: v.userinfo_url.trim(),
    scopes: v.scopes.trim().split(/\s+/).filter(Boolean).join(" "),
    field_subject: v.field_subject.trim(),
    field_username: v.field_username.trim(),
    field_email: v.field_email.trim(),
    field_display_name: v.field_display_name.trim(),
    field_email_verified: v.field_email_verified.trim(),
    field_groups: v.field_groups.trim(),
    admin_group: v.admin_group.trim(),
    trust_email: v.trust_email,
    enabled: v.enabled,
  };
  const secret = v.client_secret.trim();
  if (secret) body.client_secret = secret;
  return body;
}

export type SSOFormErrors = Partial<Record<keyof SSOFormValues, string>>;

const URL_FIELDS = ["auth_url", "token_url", "userinfo_url"] as const;

/**
 * Whether an endpoint URL is acceptable: https, or http only for localhost
 * (the server applies the same rule).
 */
export function endpointUrlError(value: string): string | null {
  const v = value.trim();
  if (!v) return "Required.";
  let u: URL;
  try {
    u = new URL(v);
  } catch {
    return "Enter a full URL, e.g. https://example.com/oauth/authorize.";
  }
  if (u.protocol === "https:") return null;
  if (u.protocol === "http:" && (u.hostname === "localhost" || u.hostname === "127.0.0.1")) {
    return null;
  }
  return "Use an https:// URL (http:// only for localhost).";
}

/**
 * Required fields and endpoint URLs. A secret is required unless one is
 * stored already (editing keeps it when left empty).
 */
export function validateSSOForm(v: SSOFormValues, hasSecret: boolean): SSOFormErrors {
  const errors: SSOFormErrors = {};
  if (!v.name.trim()) errors.name = "Required.";
  else if ([...v.name.trim()].length > 64) errors.name = "At most 64 characters.";
  if (!v.client_id.trim()) errors.client_id = "Required.";
  if (!hasSecret && !v.client_secret.trim()) errors.client_secret = "Required.";
  for (const f of URL_FIELDS) {
    const err = endpointUrlError(v[f]);
    if (err) errors[f] = err;
  }
  if (!v.field_subject.trim()) errors.field_subject = "Required.";
  if (/\s/.test(v.field_groups.trim())) errors.field_groups = "A userinfo key, without spaces.";
  if (v.admin_group.trim() && !v.field_groups.trim()) {
    errors.admin_group = "Set the groups field first.";
  }
  return errors;
}

const FORM_FIELDS: readonly (keyof SSOFormValues)[] = [
  // Longer names first, so "field_email_verified" wins over "field_email".
  "field_email_verified",
  "field_display_name",
  "field_username",
  // admin_group first: its errors also name field_groups.
  "admin_group",
  "field_groups",
  "field_subject",
  "field_email",
  "client_secret",
  "client_id",
  "userinfo_url",
  "token_url",
  "auth_url",
  "trust_email",
  "template",
  "scopes",
  "name",
];

/**
 * Where a server error belongs: a field (invalid_provider names it in its
 * message, provider_name_taken is the name) or the whole form (field null).
 */
export function serverErrorField(
  code: string,
  message: string,
): { field: keyof SSOFormValues | null; message: string } {
  switch (code) {
    case "provider_managed_by_env":
      return {
        field: null,
        message:
          "This provider is declared in .env (BEDOCU_SSO_PROVIDERS). Change it there and restart bedocu.",
      };
    case "provider_name_taken":
      return { field: "name", message: "Another provider already has this name." };
    case "secret_key_missing":
      return {
        field: null,
        message: "BEDOCU_SECRET_KEY is not set, so the client secret can't be stored.",
      };
    case "discovery_failed":
      return {
        field: null,
        message: `Could not read the issuer's OpenID configuration${message ? `: ${message}` : "."}`,
      };
    case "invalid_provider": {
      const field = FORM_FIELDS.find((f) => new RegExp(`\\b${f}\\b`).test(message)) ?? null;
      return { field, message: message || "Check the provider settings." };
    }
    default:
      return { field: null, message: message || "Could not save the provider." };
  }
}

/** The endpoints OpenID discovery found, put into the form (errors on them cleared by the caller). */
export function applyDiscovery(form: SSOFormValues, d: ProviderDiscovery): SSOFormValues {
  return { ...form, auth_url: d.auth_url, token_url: d.token_url, userinfo_url: d.userinfo_url };
}
