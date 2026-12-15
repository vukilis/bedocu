// WebAuthn (passkeys) without a dependency: the server speaks the JSON forms
// of the options and credentials (base64url for binary fields), the browser
// wants ArrayBuffers. Newer browsers convert both ways themselves
// (PublicKeyCredential.parse*OptionsFromJSON, credential.toJSON()); the
// manual paths below cover the rest.

/** Base64url (no padding) of the bytes. */
export function toBase64url(buf: ArrayBuffer | ArrayBufferView): string {
  const bytes =
    buf instanceof ArrayBuffer
      ? new Uint8Array(buf)
      : new Uint8Array(buf.buffer, buf.byteOffset, buf.byteLength);
  let bin = "";
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/, "");
}

/** The bytes of a base64url (or plain base64) string, padded or not. */
export function fromBase64url(s: string): ArrayBuffer {
  const b64 = s.replaceAll("-", "+").replaceAll("_", "/");
  const bin = atob(b64 + "=".repeat((4 - (b64.length % 4)) % 4));
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out.buffer;
}

/** A credential descriptor in JSON form. */
export interface CredentialDescriptorJSON {
  type: string;
  id: string;
  transports?: string[];
}

/** PublicKeyCredentialCreationOptionsJSON (the fields this app uses, plus any others). */
export interface CreationOptionsJSON {
  rp: { id?: string; name: string };
  user: { id: string; name: string; displayName: string };
  challenge: string;
  pubKeyCredParams: { type: string; alg: number }[];
  timeout?: number;
  excludeCredentials?: CredentialDescriptorJSON[];
  authenticatorSelection?: Record<string, unknown>;
  attestation?: string;
  extensions?: Record<string, unknown>;
  [key: string]: unknown;
}

/** PublicKeyCredentialRequestOptionsJSON. */
export interface RequestOptionsJSON {
  challenge: string;
  timeout?: number;
  rpId?: string;
  allowCredentials?: CredentialDescriptorJSON[];
  userVerification?: string;
  extensions?: Record<string, unknown>;
  [key: string]: unknown;
}

/** The JSON form of a PublicKeyCredential (registration or assertion). */
export interface CredentialJSON {
  id: string;
  rawId: string;
  type: string;
  authenticatorAttachment?: string | null;
  clientExtensionResults: Record<string, unknown>;
  response: Record<string, unknown>;
}

/** go-webauthn wraps the options as {publicKey: …}; accept both shapes. */
export function unwrapOptions<T>(options: T | { publicKey: T }): T {
  if (typeof options === "object" && options !== null && "publicKey" in options) {
    return (options as { publicKey: T }).publicKey;
  }
  return options as T;
}

function descriptors(
  list?: CredentialDescriptorJSON[],
): PublicKeyCredentialDescriptor[] | undefined {
  return list?.map((c) => ({
    ...c,
    type: c.type as PublicKeyCredentialType,
    id: fromBase64url(c.id),
    transports: c.transports as AuthenticatorTransport[] | undefined,
  }));
}

/** The static JSON parsers newer browsers have (typed loosely: not in every lib). */
interface PKCStatic {
  parseCreationOptionsFromJSON?: (o: unknown) => PublicKeyCredentialCreationOptions;
  parseRequestOptionsFromJSON?: (o: unknown) => PublicKeyCredentialRequestOptions;
  isConditionalMediationAvailable?: () => Promise<boolean>;
}

function pkc(): PKCStatic | undefined {
  return typeof window !== "undefined" && "PublicKeyCredential" in window
    ? (window.PublicKeyCredential as unknown as PKCStatic)
    : undefined;
}

/** Manual conversion of creation options (exported for tests). */
export function parseCreationOptions(o: CreationOptionsJSON): PublicKeyCredentialCreationOptions {
  return {
    ...(o as object),
    challenge: fromBase64url(o.challenge),
    user: { ...o.user, id: fromBase64url(o.user.id) },
    pubKeyCredParams: o.pubKeyCredParams as PublicKeyCredentialParameters[],
    excludeCredentials: descriptors(o.excludeCredentials),
  } as PublicKeyCredentialCreationOptions;
}

/** Manual conversion of request options (exported for tests). */
export function parseRequestOptions(o: RequestOptionsJSON): PublicKeyCredentialRequestOptions {
  return {
    ...(o as object),
    challenge: fromBase64url(o.challenge),
    allowCredentials: descriptors(o.allowCredentials),
  } as PublicKeyCredentialRequestOptions;
}

function creationOptions(o: CreationOptionsJSON): PublicKeyCredentialCreationOptions {
  const parse = pkc()?.parseCreationOptionsFromJSON;
  if (parse) {
    try {
      return parse.call(window.PublicKeyCredential, o);
    } catch {
      // Fall back to the manual conversion (e.g. an unknown extra field).
    }
  }
  return parseCreationOptions(o);
}

function requestOptions(o: RequestOptionsJSON): PublicKeyCredentialRequestOptions {
  const parse = pkc()?.parseRequestOptionsFromJSON;
  if (parse) {
    try {
      return parse.call(window.PublicKeyCredential, o);
    } catch {
      // Fall back to the manual conversion.
    }
  }
  return parseRequestOptions(o);
}

/** The shape of a credential this module serializes (structural, for tests). */
export interface CredentialLike {
  id: string;
  rawId: ArrayBuffer;
  type: string;
  authenticatorAttachment?: string | null;
  response: object;
  getClientExtensionResults(): object;
  toJSON?: () => unknown;
}

const BINARY_FIELDS = [
  "clientDataJSON",
  "attestationObject",
  "authenticatorData",
  "signature",
  "userHandle",
] as const;

/** The JSON form of a credential: credential.toJSON() when it exists, else built by hand. */
export function credentialToJSON(cred: CredentialLike): CredentialJSON {
  if (typeof cred.toJSON === "function") {
    try {
      return cred.toJSON() as CredentialJSON;
    } catch {
      // Some password managers' polyfills throw here: build it by hand.
    }
  }
  const src = cred.response as Record<string, unknown> & {
    getTransports?: () => string[];
  };
  const response: Record<string, unknown> = {};
  for (const key of BINARY_FIELDS) {
    const v = src[key];
    if (v instanceof ArrayBuffer || ArrayBuffer.isView(v)) response[key] = toBase64url(v);
  }
  if (typeof src.getTransports === "function") {
    try {
      response.transports = src.getTransports();
    } catch {
      // Optional.
    }
  }
  return {
    id: cred.id,
    rawId: toBase64url(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment ?? null,
    clientExtensionResults: (cred.getClientExtensionResults() ?? {}) as Record<string, unknown>,
    response,
  };
}

/** The browser has the WebAuthn API at all (and a secure context). */
export function isPasskeySupported(): boolean {
  return (
    typeof window !== "undefined" &&
    window.isSecureContext !== false &&
    typeof window.PublicKeyCredential === "function" &&
    typeof navigator.credentials?.get === "function"
  );
}

/** Passkey autofill (mediation "conditional") works in this browser. */
export async function isConditionalAvailable(): Promise<boolean> {
  if (!isPasskeySupported()) return false;
  const check = pkc()?.isConditionalMediationAvailable;
  if (!check) return false;
  try {
    return await check.call(window.PublicKeyCredential);
  } catch {
    return false;
  }
}

/** The user closed the browser's dialog, it timed out, or the request was aborted. */
export class PasskeyCancelled extends Error {
  constructor() {
    super("cancelled");
    this.name = "PasskeyCancelled";
  }
}

/** NotAllowedError (dismissed, timed out) and AbortError mean "cancelled": no error shown. */
export function isCancelError(e: unknown): boolean {
  if (e instanceof PasskeyCancelled) return true;
  const name = typeof e === "object" && e !== null && "name" in e ? (e as Error).name : "";
  return name === "NotAllowedError" || name === "AbortError";
}

function rethrow(e: unknown): never {
  if (isCancelError(e)) throw new PasskeyCancelled();
  throw e;
}

/** Creates a passkey from the server's options; resolves to its JSON form. */
export async function createPasskey(
  options: CreationOptionsJSON | { publicKey: CreationOptionsJSON },
  signal?: AbortSignal,
): Promise<CredentialJSON> {
  let cred: Credential | null;
  try {
    cred = await navigator.credentials.create({
      publicKey: creationOptions(unwrapOptions(options)),
      signal,
    });
  } catch (e) {
    rethrow(e);
  }
  if (!cred) throw new PasskeyCancelled();
  return credentialToJSON(cred as unknown as CredentialLike);
}

/**
 * Asks for a passkey assertion. mediation "conditional" waits for the user to
 * pick a passkey from the username field's autofill (until aborted).
 */
export async function getPasskey(
  options: RequestOptionsJSON | { publicKey: RequestOptionsJSON },
  opts: { signal?: AbortSignal; conditional?: boolean } = {},
): Promise<CredentialJSON> {
  let cred: Credential | null;
  try {
    cred = await navigator.credentials.get({
      publicKey: requestOptions(unwrapOptions(options)),
      signal: opts.signal,
      ...(opts.conditional ? { mediation: "conditional" as CredentialMediationRequirement } : {}),
    });
  } catch (e) {
    rethrow(e);
  }
  if (!cred) throw new PasskeyCancelled();
  return credentialToJSON(cred as unknown as CredentialLike);
}

/** A default passkey name from the user agent: "Firefox on Linux", else "Passkey". */
export function defaultPasskeyName(ua: string): string {
  const browser = /Edg\//.test(ua)
    ? "Edge"
    : /OPR\//.test(ua)
      ? "Opera"
      : /Firefox\//.test(ua)
        ? "Firefox"
        : /Chrome\//.test(ua)
          ? "Chrome"
          : /Safari\//.test(ua)
            ? "Safari"
            : "";
  const os = /iPhone|iPad|iPod/.test(ua)
    ? "iOS"
    : /Android/.test(ua)
      ? "Android"
      : /Mac OS X|Macintosh/.test(ua)
        ? "macOS"
        : /Windows/.test(ua)
          ? "Windows"
          : /CrOS/.test(ua)
            ? "ChromeOS"
            : /Linux/.test(ua)
              ? "Linux"
              : "";
  if (browser && os) return `${browser} on ${os}`;
  return browser || os || "Passkey";
}
