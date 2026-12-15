// SSO provider templates (decided 2026-12-13, Memos-style): they live only in
// the client and prefill the provider form; the server stores the resolved
// values plus the template id.
import type {
  AdminSSOProvider,
  AdminSSOProviderInput,
  ProviderDiscovery,
  SSOTemplate,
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
  trust_email: boolean;
  enabled: boolean;
}

/** What a template prefills: endpoints, scopes and the field mapping. */
type TemplateValues = Pick<
  SSOFormValues,
  | "auth_url"
  | "token_url"
  | "userinfo_url"
  | "scopes"
  | "field_subject"
  | "field_username"
  | "field_email"
  | "field_display_name"
  | "field_email_verified"
  | "trust_email"
>;

export interface SSOTemplateDef {
  id: SSOTemplate;
  label: string;
  /** A short line under the template picker. */
  hint: string;
  values: TemplateValues;
}

export const SSO_TEMPLATES: readonly SSOTemplateDef[] = [
  {
    id: "github",
    label: "GitHub",
    hint: "GitHub OAuth app. The primary verified email is read from the GitHub API.",
    values: {
      auth_url: "https://github.com/login/oauth/authorize",
      token_url: "https://github.com/login/oauth/access_token",
      userinfo_url: "https://api.github.com/user",
      scopes: "read:user user:email",
      field_subject: "id",
      field_username: "login",
      field_email: "email",
      field_display_name: "name",
      field_email_verified: "",
      trust_email: false,
    },
  },
  {
    id: "gitlab",
    label: "GitLab",
    hint: "GitLab.com application. For a self-managed GitLab, replace gitlab.com in the endpoints with your host.",
    values: {
      auth_url: "https://gitlab.com/oauth/authorize",
      token_url: "https://gitlab.com/oauth/token",
      userinfo_url: "https://gitlab.com/oauth/userinfo",
      scopes: "openid profile email",
      field_subject: "sub",
      field_username: "nickname",
      field_email: "email",
      field_display_name: "name",
      field_email_verified: "email_verified",
      trust_email: false,
    },
  },
  {
    id: "google",
    label: "Google",
    hint: "OAuth client of type Web application in the Google Cloud console.",
    values: {
      auth_url: "https://accounts.google.com/o/oauth2/v2/auth",
      token_url: "https://oauth2.googleapis.com/token",
      userinfo_url: "https://openidconnect.googleapis.com/v1/userinfo",
      scopes: "openid email profile",
      field_subject: "sub",
      field_username: "email",
      field_email: "email",
      field_display_name: "name",
      field_email_verified: "email_verified",
      trust_email: false,
    },
  },
  {
    id: "oidc",
    label: "OpenID Connect",
    hint: "Any OpenID Connect provider (Keycloak, Authentik, Authelia, Zitadel, …): enter its issuer URL and discover the endpoints.",
    values: {
      auth_url: "",
      token_url: "",
      userinfo_url: "",
      scopes: "openid email profile",
      field_subject: "sub",
      field_username: "preferred_username",
      field_email: "email",
      field_display_name: "name",
      field_email_verified: "email_verified",
      trust_email: false,
    },
  },
  {
    id: "custom",
    label: "Custom",
    hint: "Any OAuth 2.0 provider with a user info endpoint (Authentik, Keycloak, Authelia, …).",
    values: {
      auth_url: "",
      token_url: "",
      userinfo_url: "",
      scopes: "openid email profile",
      field_subject: "sub",
      field_username: "preferred_username",
      field_email: "email",
      field_display_name: "name",
      field_email_verified: "email_verified",
      trust_email: false,
    },
  },
];

export function templateDef(id: string): SSOTemplateDef {
  return SSO_TEMPLATES.find((t) => t.id === id) ?? (SSO_TEMPLATES.at(-1) as SSOTemplateDef);
}

/** Templates whose provider has no natural name: the admin names it (after their IdP). */
const UNNAMED_TEMPLATES: readonly SSOTemplate[] = ["oidc", "custom"];

/** A new provider's form, prefilled from a template (named after it, except OIDC and Custom). */
export function templateForm(template: SSOTemplate): SSOFormValues {
  const def = templateDef(template);
  return {
    name: UNNAMED_TEMPLATES.includes(template) ? "" : def.label,
    template,
    client_id: "",
    client_secret: "",
    ...def.values,
    enabled: true,
  };
}

/**
 * Switches a new provider's template: endpoints, scopes and mapping are
 * prefilled again; the credentials and Enabled stay. The name follows the
 * template while it is still the previous template's default.
 */
export function switchTemplate(form: SSOFormValues, template: SSOTemplate): SSOFormValues {
  const next = templateForm(template);
  const nameIsDefault = form.name.trim() === "" || form.name === templateForm(form.template).name;
  return {
    ...next,
    name: nameIsDefault ? next.name : form.name,
    client_id: form.client_id,
    client_secret: form.client_secret,
    enabled: form.enabled,
  };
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
  return errors;
}

const FORM_FIELDS: readonly (keyof SSOFormValues)[] = [
  // Longer names first, so "field_email_verified" wins over "field_email".
  "field_email_verified",
  "field_display_name",
  "field_username",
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
