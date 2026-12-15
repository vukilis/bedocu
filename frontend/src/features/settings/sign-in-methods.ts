import { googleStartUrl, ssoProviderId, ssoStartUrl } from "@/lib/api/auth";
import { authMethodLabel } from "@/lib/auth-methods";

/** Where a method row's action leads: the Email, Password or Passkeys card. */
export type MethodTarget = "email" | "password" | "passkeys";

/** A row's next step: jump to a card, or leave the page (Link Google). */
export type MethodAction =
  | { label: string; target: MethodTarget }
  | { label: string; href: string };

/** One row of Settings → Security → Sign-in methods. */
export interface MethodState {
  /** "Password", "Email code", … */
  label: string;
  /** Short state of this account for the method. */
  state: string;
  /** ready: usable now; action: needs a step; unavailable: not implemented yet. */
  tone: "ready" | "action" | "unavailable";
  /** The button, if there is a next step. */
  action?: MethodAction;
}

/** What the rows need to know about the account. */
export interface MethodUser {
  email: string;
  email_verified: boolean;
  has_password: boolean;
  /** How many passkeys the account has; undefined while unknown. */
  passkeys?: number;
}

/** Where Settings sends a link: back to the Security tab. */
const LINK_REDIRECT = "/settings?tab=security";

/** Linking Google from Settings: a full-page flow that comes back to this tab. */
export const GOOGLE_LINK_URL = googleStartUrl({ link: true, redirect: LINK_REDIRECT });

/** Linking an SSO provider from Settings (full page, like Google). */
export function ssoLinkUrl(id: number): string {
  return ssoStartUrl(id, { link: true, redirect: LINK_REDIRECT });
}

/** A linked identity as the rows need it. */
export interface IdentityRef {
  provider: string;
  email: string;
}

/** A linked identity's row: "Linked · <email>". */
function linkedState(label: string, linked: IdentityRef): MethodState {
  return { label, state: linked.email ? `Linked · ${linked.email}` : "Linked", tone: "ready" };
}

/**
 * What a method means for this account and what to do next. methodLabel is
 * the label /auth/methods gives (an SSO provider's name).
 */
export function methodState(
  methodId: string,
  user: MethodUser,
  identities: readonly IdentityRef[] = [],
  methodLabel?: string,
): MethodState {
  const ssoId = ssoProviderId(methodId);
  if (ssoId !== null) {
    const label = methodLabel || "Single sign-on";
    const linked = identities.find((i) => i.provider === methodId);
    if (linked) return linkedState(label, linked);
    return {
      label,
      state: "Not linked",
      tone: "action",
      action: { label: `Link ${label}`, href: ssoLinkUrl(ssoId) },
    };
  }
  const name = authMethodLabel(methodId);
  const label = name.charAt(0).toUpperCase() + name.slice(1);
  switch (methodId) {
    case "password":
      return user.has_password
        ? { label, state: "Set", tone: "ready", action: { label: "Change", target: "password" } }
        : {
            label,
            state: "Not set",
            tone: "action",
            action: { label: "Set password", target: "password" },
          };
    case "email_code":
    case "magic_link": {
      const what = methodId === "email_code" ? "Codes" : "Links";
      if (user.email && user.email_verified) {
        return { label, state: `Ready · ${what.toLowerCase()} go to ${user.email}`, tone: "ready" };
      }
      if (user.email) {
        return {
          label,
          state: "Needs a verified email",
          tone: "action",
          action: { label: "Verify", target: "email" },
        };
      }
      return {
        label,
        state: "Needs an email address",
        tone: "action",
        action: { label: "Add an email", target: "email" },
      };
    }
    case "google": {
      const linked = identities.find((i) => i.provider === "google");
      if (linked) return linkedState(label, linked);
      return {
        label,
        state: "Not linked",
        tone: "action",
        action: { label: "Link Google", href: GOOGLE_LINK_URL },
      };
    }
    case "passkey": {
      if (user.passkeys === undefined) return { label, state: "Checking…", tone: "unavailable" };
      if (user.passkeys > 0) {
        return {
          label,
          state: user.passkeys === 1 ? "1 passkey" : `${user.passkeys} passkeys`,
          tone: "ready",
          action: { label: "Manage", target: "passkeys" },
        };
      }
      return {
        label,
        state: "No passkey yet",
        tone: "action",
        action: { label: "Add a passkey", target: "passkeys" },
      };
    }
    default:
      return { label, state: "Not available yet", tone: "unavailable" };
  }
}

/** "Google", "SSO" (a GUI provider) for a linked identity's provider. */
export function providerLabel(provider: string): string {
  const name = authMethodLabel(provider);
  return name.charAt(0).toUpperCase() + name.slice(1);
}

/** A provider the account can still link: Google or an SSO provider. */
export interface LinkableProvider {
  id: string;
  label: string;
  /** Icon: an SSO template, or "google". */
  template: string;
  href: string;
}

/**
 * The offered methods that link an external account (google, sso:*) and that
 * this account has not linked yet, in the login page's order.
 */
export function linkableProviders(
  methods: readonly { id: string; label: string; template?: string }[],
  identities: readonly IdentityRef[],
): LinkableProvider[] {
  const out: LinkableProvider[] = [];
  for (const m of methods) {
    if (identities.some((i) => i.provider === m.id)) continue;
    if (m.id === "google") {
      out.push({ id: m.id, label: "Google", template: "google", href: GOOGLE_LINK_URL });
      continue;
    }
    const ssoId = ssoProviderId(m.id);
    if (ssoId !== null) {
      out.push({
        id: m.id,
        label: m.label,
        template: m.template ?? "custom",
        href: ssoLinkUrl(ssoId),
      });
    }
  }
  return out;
}

/** A linked identity's name: the server's label, else the provider id's. */
export function identityLabel(identity: { provider: string; label?: string }): string {
  return identity.label || providerLabel(identity.provider);
}
