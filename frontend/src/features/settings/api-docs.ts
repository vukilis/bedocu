import type {
  ApiErrorCodeInfo,
  ApiOperation,
  ApiParameter,
  JsonSchema,
  OpenApi,
} from "@/lib/api/openapi";
import { resourceLabel } from "./api-keys";

// Helpers of Settings → API docs (no React: tested on their own): what the
// page shows, worked out from openapi.json.

/** One request of the API. */
export interface Endpoint {
  id: string;
  /** Upper case. */
  method: string;
  path: string;
  summary: string;
  /** Paragraphs without the scope line, which `scopes` covers. */
  details: string[];
  resource: string;
  /** Scopes an API key needs; empty for a public endpoint. */
  scopes: string[];
  operation: ApiOperation;
}

export interface EndpointGroup {
  resource: string;
  label: string;
  text: string;
  endpoints: Endpoint[];
}

const METHODS = ["get", "post", "put", "patch", "delete"];

/** The title of a resource, as in the scopes of an API key. */
export function groupLabel(resource: string): string {
  const { label } = resourceLabel(resource);
  return label.charAt(0).toUpperCase() + label.slice(1);
}

/** Every endpoint by resource, in the order of the description's tags. */
export function endpointGroups(spec: OpenApi): EndpointGroup[] {
  const groups = spec.tags.map(
    (t): EndpointGroup => ({
      resource: t.name,
      label: groupLabel(t.name),
      text: t.description,
      endpoints: [],
    }),
  );
  for (const [path, item] of Object.entries(spec.paths)) {
    for (const method of METHODS) {
      const operation = item[method];
      if (!operation) continue;
      const resource = operation.tags[0] ?? "";
      groups
        .find((g) => g.resource === resource)
        ?.endpoints.push({
          id: operation.operationId,
          method: method.toUpperCase(),
          path,
          summary: operation.summary,
          details: operation.description
            .split("\n\n")
            .filter((p) => p !== "" && !p.startsWith("Required scope")),
          resource,
          scopes: operation["x-required-scopes"] ?? [],
          operation,
        });
    }
  }
  return groups.filter((g) => g.endpoints.length > 0);
}

/** The endpoints that hold every word of the filter; groups left empty drop out. */
export function filterGroups(groups: EndpointGroup[], filter: string): EndpointGroup[] {
  const words = filter.toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length === 0) return groups;
  return groups
    .map((g) => ({
      ...g,
      endpoints: g.endpoints.filter((e) => {
        const text =
          `${e.method} ${e.path} ${e.summary} ${g.label} ${g.resource} ${e.scopes.join(" ")}`.toLowerCase();
        return words.every((w) => text.includes(w));
      }),
    }))
    .filter((g) => g.endpoints.length > 0);
}

/** The scopes of each resource, for the table in the guide. */
export function scopeRows(
  spec: OpenApi,
): { resource: string; label: string; text: string; read?: string; write?: string }[] {
  const used = new Set<string>();
  for (const item of Object.values(spec.paths)) {
    for (const op of Object.values(item)) {
      for (const s of op["x-required-scopes"] ?? []) used.add(s);
    }
  }
  return spec.tags.flatMap(({ name, description }) => {
    const read = used.has(`${name}:read`) ? `${name}:read` : undefined;
    const write = used.has(`${name}:write`) ? `${name}:write` : undefined;
    if (!read && !write) return [];
    return [{ resource: name, label: groupLabel(name), text: description, read, write }];
  });
}

/** Follows $ref; the name tells a recursive type. */
function resolve(spec: OpenApi, schema: JsonSchema): { schema: JsonSchema; name?: string } {
  const name = schema.$ref?.split("/").pop();
  if (!name) return { schema };
  return { schema: spec.components.schemas[name] ?? {}, name };
}

/** A schema without "or null": the schema proper and whether null is possible. */
function unwrapNull(schema: JsonSchema): { schema: JsonSchema; nullable: boolean } {
  if (schema.anyOf) {
    const proper = schema.anyOf.find((s) => s.type !== "null");
    if (proper && schema.anyOf.length === 2) return { schema: proper, nullable: true };
  }
  if (Array.isArray(schema.type)) {
    const types = schema.type.filter((t) => t !== "null");
    return { schema: { ...schema, type: types[0] }, nullable: types.length < schema.type.length };
  }
  return { schema, nullable: false };
}

/** The type of a value in words: "integer or null", "list of objects". */
export function typeText(spec: OpenApi, raw: JsonSchema): string {
  const { schema: proper, nullable } = unwrapNull(raw);
  const { schema } = resolve(spec, proper);
  const text = (() => {
    if (schema.anyOf) return schema.anyOf.map((s) => typeText(spec, s)).join(" or ");
    if (schema.type === "array") {
      const item = schema.items ? typeText(spec, schema.items) : "any";
      return `list of ${/^(string|integer|number|boolean|object)$/.test(item) ? `${item}s` : item}`;
    }
    if (schema.type === "object" && schema.additionalProperties) {
      return `object: any key → ${typeText(spec, schema.additionalProperties)}`;
    }
    if (schema.format === "binary") return "file";
    if (typeof schema.type === "string") return schema.type;
    return "any";
  })();
  return nullable ? `${text} or null` : text;
}

/** One line of a list of fields; nested fields follow their parent, one level deeper. */
export interface FieldRow {
  key: string;
  name: string;
  depth: number;
  type: string;
  /** Always sent; for answers every field that is not optional. */
  required: boolean;
  text: string;
  values: string[];
}

function enumValues(schema: JsonSchema): string[] {
  return (schema.enum ?? []).filter((v): v is string => v !== null);
}

/** The fields of a JSON body, nested ones included. */
export function fieldRows(spec: OpenApi, schema: JsonSchema): FieldRow[] {
  const out: FieldRow[] = [];
  // Types already open above a field: a recursive one is not opened again.
  const walk = (raw: JsonSchema, prefix: string, depth: number, above: string[]) => {
    const { schema: s, name } = resolve(spec, unwrapNull(raw).schema);
    if (name && above.includes(name)) return;
    const within = name ? [...above, name] : above;
    if (s.items) walk(s.items, `${prefix}[]`, depth, within);
    if (s.additionalProperties) walk(s.additionalProperties, `${prefix}{}`, depth, within);
    for (const [field, value] of Object.entries(s.properties ?? {})) {
      const key = `${prefix}.${field}`;
      out.push({
        key,
        name: field,
        depth,
        type: typeText(spec, value),
        required: s.required?.includes(field) ?? false,
        text: value.description ?? "",
        values: enumValues(value),
      });
      walk(value, key, depth + 1, within);
    }
  };
  walk(schema, "", 0, []);
  return out;
}

/** A parameter as a field row. */
export function parameterRow(spec: OpenApi, p: ApiParameter): FieldRow {
  const def = p.schema.default;
  return {
    key: `${p.in}:${p.name}`,
    name: p.name,
    depth: 0,
    type: typeText(spec, p.schema),
    required: p.required ?? false,
    text: def === undefined ? p.description : `${p.description} (default \`${def}\`)`,
    values: enumValues(p.schema),
  };
}

export interface EndpointError extends ApiErrorCodeInfo {
  status: string;
}

/** The error codes nearly every endpoint can answer. */
export function usualErrors(spec: OpenApi): EndpointError[] {
  // Every shared answer but "Error" lists its codes; the status is in none
  // of them, so take it from an endpoint that refers to it.
  const status = new Map<string, string>();
  for (const item of Object.values(spec.paths)) {
    for (const op of Object.values(item)) {
      for (const [code, res] of Object.entries(op.responses)) {
        const name = res.$ref?.split("/").pop();
        if (name) status.set(name, code);
      }
    }
  }
  return Object.entries(spec.components.responses).flatMap(([name, res]) =>
    (res["x-error-codes"] ?? []).map((e) => ({ ...e, status: status.get(name) ?? "" })),
  );
}

/** The error codes of an endpoint besides the usual ones. */
export function ownErrors(spec: OpenApi, op: ApiOperation): EndpointError[] {
  const usual = new Set(usualErrors(spec).map((e) => e.code));
  return Object.entries(op.responses).flatMap(([status, res]) =>
    (res["x-error-codes"] ?? []).filter((e) => !usual.has(e.code)).map((e) => ({ ...e, status })),
  );
}

/** The success answer: its status and JSON body or the media types of a file. */
export function successAnswer(op: ApiOperation): {
  status: string;
  schema?: JsonSchema;
  files: string[];
} {
  const [status = "200", res] =
    Object.entries(op.responses).find(([code]) => code.startsWith("2")) ?? [];
  const content = res?.content ?? {};
  return {
    status,
    schema: content["application/json"]?.schema,
    files: Object.keys(content).filter((t) => t !== "application/json"),
  };
}

/** One day, for the from and to of a time range. */
const DAY_START = 1766620800000;

const EXAMPLES: Record<string, string> = {
  content: "# Hello",
  folder: "guides",
  token: "0123456789abcdef",
  tag: "draft",
  from: "draft",
  to: "idea",
  q: "backup",
  path: "docs/setup",
};

/** A value to show in an example request. */
function exampleValue(spec: OpenApi, name: string, raw: JsonSchema): unknown {
  const { schema } = resolve(spec, unwrapNull(raw).schema);
  const [first] = enumValues(schema).filter(Boolean);
  if (first !== undefined) return first;
  switch (schema.type) {
    case "integer":
    case "number":
      if (name === "from") return DAY_START;
      return name === "to" ? DAY_START + 24 * 60 * 60 * 1000 : 1;
    case "boolean":
      return true;
    case "array":
      return schema.items ? [exampleValue(spec, name, schema.items)] : [];
    case "object":
      return exampleBody(spec, schema);
    default:
      return EXAMPLES[name] ?? "Example";
  }
}

/**
 * The smallest useful body: what is required, else one field. That is the
 * display name where there is one: a pasted example must not rename the
 * account someone signs in with.
 */
export function exampleBody(spec: OpenApi, raw: JsonSchema): Record<string, unknown> {
  const { schema } = resolve(spec, raw);
  const fields = Object.entries(schema.properties ?? {});
  const needed = fields.filter(([name]) => schema.required?.includes(name) || name === "content");
  const one = fields.find(([name]) => name === "display_name") ?? fields[0];
  return Object.fromEntries(
    (needed.length > 0 ? needed : one ? [one] : []).map(([name, s]) => [
      name,
      exampleValue(spec, name, s),
    ]),
  );
}

/** Quotes text for a POSIX shell. */
export function shellQuote(text: string): string {
  return `'${text.replaceAll("'", "'\\''")}'`;
}

/** The header every request with an API key carries; the key comes from $BEDOCU_KEY. */
const AUTH = '-H "Authorization: Bearer $BEDOCU_KEY"';

/** A curl command for the endpoint that works once the ids are filled in. */
export function curlExample(spec: OpenApi, base: string, e: Endpoint): string {
  const params = e.operation.parameters ?? [];
  const path = e.path.replace(/\{([a-z_]+)\}/g, (_, name: string) => {
    const p = params.find((q) => q.in === "path" && q.name === name);
    return p?.schema.type === "integer" ? "1" : name.toUpperCase();
  });
  const query = params
    .filter((p) => p.in === "query" && p.required)
    .map((p) => `${p.name}=${encodeURIComponent(String(exampleValue(spec, p.name, p.schema)))}`)
    .join("&");

  const parts = [
    `curl ${e.method === "GET" ? "" : `-X ${e.method} `}${shellQuote(base + path + (query && `?${query}`))}`,
  ];
  if (e.scopes.length > 0) parts.push(AUTH);
  for (const p of params) {
    if (p.in === "header" && p.required) parts.push(`-H ${shellQuote(`${p.name}: 1`)}`);
  }
  for (const [type, { schema }] of Object.entries(e.operation.requestBody?.content ?? {})) {
    if (type === "application/json") {
      parts.push(
        `-H ${shellQuote("Content-Type: application/json")}`,
        `-d ${shellQuote(JSON.stringify(exampleBody(spec, schema)))}`,
      );
    } else if (type === "multipart/form-data") {
      parts.push("-F file=@image.png");
    } else {
      parts.push(`-H ${shellQuote(`Content-Type: ${type}`)}`, "--data-binary @backup.zip");
    }
  }
  const [file] = successAnswer(e.operation).files;
  if (file) parts.push(file === "application/zip" ? "-o backup.zip" : "-O");
  return parts.join(" \\\n  ");
}
