import { useQuery } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";

// GET /api/v1/openapi.json (v9.0.0, Go: internal/httpapi/openapi.go): only
// the parts of OpenAPI 3.1 the server writes and the API docs page reads.

export interface JsonSchema {
  $ref?: string;
  type?: string | string[];
  format?: string;
  description?: string;
  enum?: (string | null)[];
  default?: string | number | boolean;
  properties?: Record<string, JsonSchema>;
  required?: string[];
  items?: JsonSchema;
  additionalProperties?: JsonSchema;
  anyOf?: JsonSchema[];
}

export interface ApiParameter {
  name: string;
  in: "path" | "query" | "header";
  required?: boolean;
  description: string;
  schema: JsonSchema;
}

/** Bodies by media type. */
type ApiContent = Record<string, { schema: JsonSchema }>;

export interface ApiErrorCodeInfo {
  code: string;
  description: string;
}

export interface ApiResponse {
  /** Set instead of the rest for a shared answer in components.responses. */
  $ref?: string;
  description?: string;
  content?: ApiContent;
  "x-error-codes"?: ApiErrorCodeInfo[];
}

export interface ApiOperation {
  tags: string[];
  summary: string;
  /** Markdown, limited to paragraphs and `code`. */
  description: string;
  operationId: string;
  /** Empty = no API key needed (public). */
  security?: unknown[];
  "x-required-scopes"?: string[];
  parameters?: ApiParameter[];
  requestBody?: { description?: string; content: ApiContent };
  responses: Record<string, ApiResponse>;
}

export interface OpenApi {
  info: { title: string; version: string };
  tags: { name: string; description: string }[];
  paths: Record<string, Record<string, ApiOperation>>;
  components: {
    schemas: Record<string, JsonSchema>;
    responses: Record<string, ApiResponse>;
  };
}

/** The API description of this instance. It only changes with a new binary. */
export function useOpenApi() {
  return useQuery({
    queryKey: queryKeys.openApi,
    queryFn: ({ signal }) => api.get<OpenApi>("openapi.json", { signal }),
    staleTime: Number.POSITIVE_INFINITY,
  });
}
