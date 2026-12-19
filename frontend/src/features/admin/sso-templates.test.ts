import { describe, expect, it } from "vitest";
import type { AdminSSOProvider, SSOTemplateInfo, SSOTemplateValues } from "@/lib/api/types";
import {
  applyDiscovery,
  endpointUrlError,
  envVarPrefix,
  formBody,
  providerForm,
  serverErrorField,
  switchTemplate,
  templateDef,
  templateForm,
  validateSSOForm,
} from "./sso-templates";

const GENERIC: SSOTemplateValues = {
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
};

/** The templates as GET /api/v1/admin/auth/providers sends them (Go: internal/ssotemplates). */
const TEMPLATES: SSOTemplateInfo[] = [
  {
    id: "github",
    label: "GitHub",
    hint: "GitHub OAuth app.",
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
    hint: "GitLab.com application.",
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
    hint: "Google Cloud OAuth client.",
    values: {
      ...GENERIC,
      auth_url: "https://accounts.google.com/o/oauth2/v2/auth",
      token_url: "https://oauth2.googleapis.com/token",
      userinfo_url: "https://openidconnect.googleapis.com/v1/userinfo",
      field_username: "email",
    },
  },
  { id: "oidc", label: "OpenID Connect", hint: "Any OpenID Connect provider.", values: GENERIC },
  { id: "custom", label: "Custom", hint: "Any OAuth 2.0 provider.", values: GENERIC },
];

describe("templateForm", () => {
  it("prefills GitHub", () => {
    const f = templateForm(TEMPLATES, "github");
    expect(f).toMatchObject({
      name: "GitHub",
      template: "github",
      auth_url: "https://github.com/login/oauth/authorize",
      token_url: "https://github.com/login/oauth/access_token",
      userinfo_url: "https://api.github.com/user",
      scopes: "read:user user:email",
      field_subject: "id",
      field_username: "login",
      field_email_verified: "",
      trust_email: false,
      enabled: true,
    });
  });

  it("prefills GitLab, Google and Custom", () => {
    expect(templateForm(TEMPLATES, "gitlab")).toMatchObject({
      userinfo_url: "https://gitlab.com/oauth/userinfo",
      field_username: "nickname",
      field_email_verified: "email_verified",
    });
    expect(templateForm(TEMPLATES, "google")).toMatchObject({
      auth_url: "https://accounts.google.com/o/oauth2/v2/auth",
      field_username: "email",
    });
    expect(templateForm(TEMPLATES, "custom")).toMatchObject({
      name: "",
      auth_url: "",
      scopes: "openid email profile",
      field_username: "preferred_username",
    });
  });

  it("prefills OpenID Connect without endpoints or a name", () => {
    expect(templateForm(TEMPLATES, "oidc")).toMatchObject({
      name: "",
      template: "oidc",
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
    });
  });

  it("falls back to a blank template the list doesn't have", () => {
    expect(templateDef([], "gitlab")).toMatchObject({ id: "gitlab", label: "Gitlab", hint: "" });
    expect(templateDef([], "oidc").label).toBe("OpenID Connect");
    expect(templateForm([], "custom")).toMatchObject({
      name: "",
      template: "custom",
      auth_url: "",
      field_subject: "",
      enabled: true,
    });
  });
});

describe("switchTemplate", () => {
  it("re-prefills and keeps the credentials", () => {
    const f = {
      ...templateForm(TEMPLATES, "github"),
      client_id: "id",
      client_secret: "s",
      enabled: false,
    };
    const g = switchTemplate(TEMPLATES, f, "gitlab");
    expect(g).toMatchObject({
      name: "GitLab",
      template: "gitlab",
      client_id: "id",
      client_secret: "s",
      enabled: false,
      field_subject: "sub",
    });
  });

  it("keeps a name the admin typed", () => {
    const f = { ...templateForm(TEMPLATES, "github"), name: "Company GitHub" };
    expect(switchTemplate(TEMPLATES, f, "custom").name).toBe("Company GitHub");
    expect(switchTemplate(TEMPLATES, templateForm(TEMPLATES, "google"), "custom").name).toBe("");
  });
});

describe("formBody", () => {
  it("trims, normalizes scopes and drops an empty secret", () => {
    const body = formBody({
      ...templateForm(TEMPLATES, "custom"),
      name: "  Acme ",
      client_id: " cid ",
      scopes: "  openid   email\nprofile ",
      auth_url: " https://a.example/auth ",
    });
    expect(body.name).toBe("Acme");
    expect(body.client_id).toBe("cid");
    expect(body.scopes).toBe("openid email profile");
    expect(body.auth_url).toBe("https://a.example/auth");
    expect("client_secret" in body).toBe(false);
    expect(
      formBody({ ...templateForm(TEMPLATES, "custom"), client_secret: "x" }).client_secret,
    ).toBe("x");
  });
});

describe("providerForm", () => {
  it("leaves the secret empty", () => {
    const p: AdminSSOProvider = {
      id: 1,
      source: "gui",
      env_key: "",
      managed: false,
      ...formBody(templateForm(TEMPLATES, "github")),
      has_secret: true,
      position: 0,
      redirect_url: "https://docs.example/api/v1/auth/sso/1/callback",
      status: "ok",
      created_at: 0,
      updated_at: 0,
      identities_count: 0,
      last_used_at: null,
    };
    const f = providerForm(p);
    expect(f.client_secret).toBe("");
    expect(f.name).toBe("GitHub");
    expect(f.template).toBe("github");
  });
});

describe("endpointUrlError", () => {
  it.each([
    ["https://idp.example/auth", null],
    ["http://localhost:9000/auth", null],
    ["http://127.0.0.1/auth", null],
    ["http://idp.example/auth", "https"],
    ["idp.example/auth", "full URL"],
    ["", "Required"],
    ["ftp://idp.example", "https"],
  ])("%j", (url, want) => {
    const err = endpointUrlError(url);
    if (want === null) expect(err).toBeNull();
    else expect(err).toContain(want);
  });
});

describe("validateSSOForm", () => {
  it("requires name, client id, secret, endpoints and subject", () => {
    const errs = validateSSOForm(
      { ...templateForm(TEMPLATES, "custom"), field_subject: "" },
      false,
    );
    expect(Object.keys(errs).sort()).toEqual(
      [
        "auth_url",
        "client_id",
        "client_secret",
        "field_subject",
        "name",
        "token_url",
        "userinfo_url",
      ].sort(),
    );
  });

  it("accepts a filled template and a kept secret", () => {
    const f = { ...templateForm(TEMPLATES, "github"), client_id: "cid" };
    expect(validateSSOForm(f, true)).toEqual({});
    expect(validateSSOForm(f, false)).toEqual({ client_secret: "Required." });
  });
});

describe("serverErrorField", () => {
  it("maps codes and named fields", () => {
    expect(serverErrorField("provider_name_taken", "x").field).toBe("name");
    expect(serverErrorField("secret_key_missing", "x").field).toBeNull();
    expect(serverErrorField("provider_managed_by_env", "x")).toMatchObject({
      field: null,
      message: expect.stringContaining("BEDOCU_SSO_PROVIDERS"),
    });
    expect(serverErrorField("invalid_provider", "token_url must be https").field).toBe("token_url");
    expect(serverErrorField("invalid_provider", "field_email_verified: invalid name").field).toBe(
      "field_email_verified",
    );
    expect(serverErrorField("invalid_provider", "field_email is too long").field).toBe(
      "field_email",
    );
    expect(serverErrorField("invalid_provider", "bad").field).toBeNull();
  });

  it("explains a failed discovery", () => {
    const r = serverErrorField("discovery_failed", "the issuer answered 404 Not Found");
    expect(r.field).toBeNull();
    expect(r.message).toBe(
      "Could not read the issuer's OpenID configuration: the issuer answered 404 Not Found",
    );
    expect(serverErrorField("discovery_failed", "").message).toBe(
      "Could not read the issuer's OpenID configuration.",
    );
  });
});

describe("applyDiscovery", () => {
  it("fills the endpoints and keeps the rest", () => {
    const f = { ...templateForm(TEMPLATES, "oidc"), name: "Keycloak", client_id: "cid" };
    const g = applyDiscovery(f, {
      auth_url: "https://id.example/auth",
      token_url: "https://id.example/token",
      userinfo_url: "https://id.example/userinfo",
    });
    expect(g).toEqual({
      ...f,
      auth_url: "https://id.example/auth",
      token_url: "https://id.example/token",
      userinfo_url: "https://id.example/userinfo",
    });
  });
});

describe("envVarPrefix", () => {
  it("uppercases the key", () => {
    expect(envVarPrefix("keycloak")).toBe("BEDOCU_SSO_KEYCLOAK_");
    expect(envVarPrefix("corp_idp2")).toBe("BEDOCU_SSO_CORP_IDP2_");
  });
});

describe("group mapping", () => {
  it("starts off and survives a template switch", () => {
    const f = templateForm(TEMPLATES, "oidc");
    expect(f).toMatchObject({ field_groups: "", admin_group: "" });
    const g = switchTemplate(
      TEMPLATES,
      { ...f, field_groups: "groups", admin_group: "admins" },
      "custom",
    );
    expect(g).toMatchObject({ field_groups: "groups", admin_group: "admins" });
  });

  it("is trimmed in the body and validated", () => {
    const f = {
      ...templateForm(TEMPLATES, "github"),
      client_id: "id",
      client_secret: "s",
      field_groups: " groups ",
      admin_group: " Bedocu Admins ",
    };
    expect(formBody(f)).toMatchObject({ field_groups: "groups", admin_group: "Bedocu Admins" });
    expect(validateSSOForm(f, false)).toEqual({});
    expect(validateSSOForm({ ...f, field_groups: "my groups" }, false).field_groups).toBeTruthy();
    expect(validateSSOForm({ ...f, field_groups: "" }, false).admin_group).toBeTruthy();
    expect(serverErrorField("invalid_provider", "admin_group needs field_groups").field).toBe(
      "admin_group",
    );
  });
});
