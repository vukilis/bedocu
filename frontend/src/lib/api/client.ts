import type { ClientErrorCode, ErrorBody, ErrorCode } from "./types";

export const API_BASE = "/api/v1";

/** Typed error for every failed API call. status is 0 for network failures. */
export class ApiError extends Error {
  readonly status: number;
  readonly code: ErrorCode | ClientErrorCode;
  /** The full parsed JSON error body, for codes that carry extra fields (e.g. version_conflict → current). */
  readonly body: unknown;

  constructor(
    status: number,
    code: ErrorCode | ClientErrorCode,
    message: string,
    body: unknown = undefined,
  ) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.body = body;
  }
}

export function isApiError(e: unknown): e is ApiError {
  return e instanceof ApiError;
}

type Method = "GET" | "POST" | "PUT" | "PATCH" | "DELETE";

export interface RequestOptions {
  /** JSON-serialized into the body (FormData/Blob are sent as-is). */
  body?: unknown;
  headers?: Record<string, string>;
  signal?: AbortSignal;
  /** Let the request outlive the page (e.g. releasing a lock on pagehide). */
  keepalive?: boolean;
}

function isErrorBody(v: unknown): v is ErrorBody {
  if (typeof v !== "object" || v === null || !("error" in v)) return false;
  const e = v.error;
  return (
    typeof e === "object" &&
    e !== null &&
    "code" in e &&
    typeof e.code === "string" &&
    "message" in e &&
    typeof e.message === "string"
  );
}

async function toApiError(res: Response): Promise<ApiError> {
  try {
    const body: unknown = await res.json();
    if (isErrorBody(body)) {
      return new ApiError(res.status, body.error.code, body.error.message, body);
    }
  } catch {
    // Not JSON (proxy error page, etc.): fall through.
  }
  return new ApiError(res.status, "http_error", res.statusText || `HTTP ${res.status}`);
}

/**
 * Fetch wrapper for the JSON API. `path` is relative to /api/v1 unless it
 * starts with "/" and not "/api" (e.g. "/healthz"). Mutating requests carry
 * X-Requested-With for the backend's CSRF check.
 */
export async function request<T>(
  method: Method,
  path: string,
  opts: RequestOptions = {},
): Promise<T> {
  const url = path.startsWith("/") ? path : `${API_BASE}/${path}`;
  const headers = new Headers(opts.headers);
  headers.set("Accept", "application/json");
  if (method !== "GET") headers.set("X-Requested-With", "bedocu");

  let body: BodyInit | undefined;
  if (opts.body instanceof FormData || opts.body instanceof Blob) {
    body = opts.body;
  } else if (opts.body !== undefined) {
    headers.set("Content-Type", "application/json");
    body = JSON.stringify(opts.body);
  }

  let res: Response;
  try {
    res = await fetch(url, {
      method,
      headers,
      body,
      credentials: "same-origin",
      signal: opts.signal,
      keepalive: opts.keepalive,
    });
  } catch (e) {
    if (e instanceof DOMException && e.name === "AbortError") throw e;
    throw new ApiError(0, "network_error", e instanceof Error ? e.message : "Network error");
  }

  if (!res.ok) throw await toApiError(res);
  if (res.status === 204 || res.headers.get("Content-Length") === "0") {
    return undefined as T;
  }
  try {
    return (await res.json()) as T;
  } catch {
    throw new ApiError(res.status, "invalid_response", "Invalid JSON in response");
  }
}

export const api = {
  get: <T>(path: string, opts?: Omit<RequestOptions, "body">) => request<T>("GET", path, opts),
  post: <T>(path: string, body?: unknown, opts?: RequestOptions) =>
    request<T>("POST", path, { ...opts, body }),
  put: <T>(path: string, body?: unknown, opts?: RequestOptions) =>
    request<T>("PUT", path, { ...opts, body }),
  patch: <T>(path: string, body?: unknown, opts?: RequestOptions) =>
    request<T>("PATCH", path, { ...opts, body }),
  delete: <T>(path: string, opts?: RequestOptions) => request<T>("DELETE", path, opts),
};
