import { describe, expect, it } from "vitest";
import type { AdminSSOProvider } from "@/lib/api/types";
import {
  applyDiscovery,
  endpointUrlError,
  formBody,
  providerForm,
  SSO_TEMPLATES,
  serverErrorField,
  switchTemplate,
  templateForm,
  validateSSOForm,
} from "./sso-templates";

describe("templateForm", () => {
  it("prefills GitHub", () => {
    const f = templateForm("github");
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
    expect(templateForm("gitlab")).toMatchObject({
      userinfo_url: "https://gitlab.com/oauth/userinfo",
      field_username: "nickname",
      field_email_verified: "email_verified",
    });
    expect(templateForm("google")).toMatchObject({
      auth_url: "https://accounts.google.com/o/oauth2/v2/auth",
      field_username: "email",
    });
    expect(templateForm("custom")).toMatchObject({
      name: "",
      auth_url: "",
      scopes: "openid email profile",
      field_username: "preferred_username",
    });
  });

  it("prefills OpenID Connect without endpoints or a name", () => {
    expect(templateForm("oidc")).toMatchObject({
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

  it("has one template per id", () => {
    expect(SSO_TEMPLATES.map((t) => t.id)).toEqual([
      "github",
      "gitlab",
      "google",
      "oidc",
      "custom",
    ]);
  });
});

describe("switchTemplate", () => {
  it("re-prefills and keeps the credentials", () => {
    const f = { ...templateForm("github"), client_id: "id", client_secret: "s", enabled: false };
    const g = switchTemplate(f, "gitlab");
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
    const f = { ...templateForm("github"), name: "Company GitHub" };
    expect(switchTemplate(f, "custom").name).toBe("Company GitHub");
    expect(switchTemplate(templateForm("google"), "custom").name).toBe("");
  });
});

describe("formBody", () => {
  it("trims, normalizes scopes and drops an empty secret", () => {
    const body = formBody({
      ...templateForm("custom"),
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
    expect(formBody({ ...templateForm("custom"), client_secret: "x" }).client_secret).toBe("x");
  });
});

describe("providerForm", () => {
  it("leaves the secret empty", () => {
    const p: AdminSSOProvider = {
      id: 1,
      ...formBody(templateForm("github")),
      has_secret: true,
      position: 0,
      redirect_url: "https://docs.example/api/v1/auth/sso/1/callback",
      status: "ok",
      created_at: 0,
      updated_at: 0,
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
    const errs = validateSSOForm({ ...templateForm("custom"), field_subject: "" }, false);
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
    const f = { ...templateForm("github"), client_id: "cid" };
    expect(validateSSOForm(f, true)).toEqual({});
    expect(validateSSOForm(f, false)).toEqual({ client_secret: "Required." });
  });
});

describe("serverErrorField", () => {
  it("maps codes and named fields", () => {
    expect(serverErrorField("provider_name_taken", "x").field).toBe("name");
    expect(serverErrorField("secret_key_missing", "x").field).toBeNull();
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
    const f = { ...templateForm("oidc"), name: "Keycloak", client_id: "cid" };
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
