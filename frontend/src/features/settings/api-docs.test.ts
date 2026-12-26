import { describe, expect, it } from "vitest";
import type { ApiOperation, OpenApi } from "@/lib/api/openapi";
import {
  curlExample,
  type Endpoint,
  endpointGroups,
  exampleBody,
  fieldRows,
  filterGroups,
  ownErrors,
  parameterRow,
  scopeRows,
  shellQuote,
  successAnswer,
  typeText,
  usualErrors,
} from "./api-docs";

const op = (o: Partial<ApiOperation>): ApiOperation => ({
  tags: ["documents"],
  summary: "",
  description: "",
  operationId: "",
  responses: { "200": { description: "OK" } },
  ...o,
});
const id = {
  name: "id",
  in: "path" as const,
  required: true,
  description: "Document id",
  schema: { type: "integer", format: "int64" },
};
const ref = (name: string) => ({ $ref: `#/components/schemas/${name}` });

const spec: OpenApi = {
  info: { title: "bedocu API", version: "v9.0.0" },
  tags: [
    { name: "documents", description: "Documents and their versions" },
    { name: "search", description: "Full-text search" },
    { name: "public", description: "Shared documents" },
    { name: "tags", description: "Not used" },
  ],
  paths: {
    "/api/v1/documents/{id}": {
      delete: op({
        operationId: "deleteDocument",
        summary: "Archive a document",
        parameters: [id],
        "x-required-scopes": ["documents:write"],
        responses: { "204": {}, "404": { $ref: "#/components/responses/NotFound" } },
      }),
      get: op({
        operationId: "getDocument",
        summary: "Get a document",
        description: "With its content.\n\nRequired scope: `documents:read`",
        parameters: [id],
        "x-required-scopes": ["documents:read"],
      }),
      put: op({
        operationId: "putDocument",
        summary: "Save a document",
        parameters: [
          id,
          {
            name: "If-Match",
            in: "header",
            required: true,
            description: "Version",
            schema: { type: "string" },
          },
          { name: "autosave", in: "query", description: "", schema: { type: "boolean" } },
        ],
        "x-required-scopes": ["documents:write"],
        requestBody: { content: { "application/json": { schema: ref("SaveRequest") } } },
        responses: {
          "200": { content: { "application/json": { schema: ref("Document") } } },
          "404": { $ref: "#/components/responses/NotFound" },
          "409": {
            "x-error-codes": [
              { code: "not_found", description: "Gone" },
              { code: "version_conflict", description: "It changed" },
            ],
          },
        },
      }),
    },
    "/api/v1/search": {
      get: op({
        tags: ["search"],
        operationId: "search",
        summary: "Search documents",
        parameters: [
          { name: "q", in: "query", required: true, description: "", schema: { type: "string" } },
        ],
        "x-required-scopes": ["search:read"],
      }),
    },
    "/api/v1/public/shares/{token}/attachments/{name}": {
      get: op({
        tags: ["public"],
        operationId: "publicFile",
        summary: "Download a file",
        security: [],
        responses: { "200": { content: { "*/*": { schema: { format: "binary" } } } } },
      }),
    },
  },
  components: {
    schemas: {
      SaveRequest: {
        type: "object",
        properties: {
          project_id: { type: "integer" },
          title: { type: "string" },
          content: { type: "string" },
          type: { type: "string", enum: ["documentation", "todo"] },
        },
        required: ["title"],
      },
      Document: {
        type: "object",
        properties: {
          id: { type: "integer" },
          type: { type: ["string", "null"], enum: ["documentation", "todo", null] },
          created_by: { anyOf: [ref("User"), { type: "null" }], description: "null = deleted" },
          tags: { type: "array", items: { type: "string" } },
          readers: { type: "array", items: ref("User") },
          emojis: { type: "object", additionalProperties: { type: "string" } },
          children: { type: "array", items: ref("Document") },
          meta: {},
        },
        required: ["id", "type"],
      },
      User: { type: "object", properties: { name: { type: "string" } }, required: ["name"] },
    },
    responses: {
      NotFound: { "x-error-codes": [{ code: "not_found", description: "It does not exist" }] },
      Error: { description: "Any other error" },
    },
  },
};

const endpoint = (id: string): Endpoint => {
  const e = endpointGroups(spec)
    .flatMap((g) => g.endpoints)
    .find((x) => x.id === id);
  if (!e) throw new Error(`no endpoint ${id}`);
  return e;
};

describe("endpointGroups", () => {
  it("groups by resource in tag order, reads before writes, without empty groups", () => {
    const groups = endpointGroups(spec);
    expect(groups.map((g) => [g.label, g.endpoints.map((e) => `${e.method} ${e.id}`)])).toEqual([
      ["Notes", ["GET getDocument", "PUT putDocument", "DELETE deleteDocument"]],
      ["Search", ["GET search"]],
      ["Public", ["GET publicFile"]],
    ]);
  });
  it("leaves the scope line out of the text", () => {
    expect(endpoint("getDocument").details).toEqual(["With its content."]);
    expect(endpoint("getDocument").scopes).toEqual(["documents:read"]);
    expect(endpoint("deleteDocument").details).toEqual([]);
    expect(endpoint("publicFile").scopes).toEqual([]);
  });
});

describe("filterGroups", () => {
  const found = (filter: string) =>
    filterGroups(endpointGroups(spec), filter).flatMap((g) => g.endpoints.map((e) => e.id));
  it("needs every word, in any order and case", () => {
    expect(found("SAVE doc")).toEqual(["putDocument"]);
    expect(found("delete /documents")).toEqual(["deleteDocument"]);
    expect(found("notes")).toEqual(["getDocument", "putDocument", "deleteDocument"]);
    expect(found("documents:write")).toEqual(["putDocument", "deleteDocument"]);
    expect(found("save search")).toEqual([]);
  });
  it("keeps everything without a filter", () => {
    expect(found("  ")).toHaveLength(5);
  });
});

describe("scopeRows", () => {
  it("lists the scopes endpoints ask for", () => {
    expect(scopeRows(spec).map((r) => [r.label, r.read, r.write])).toEqual([
      ["Notes", "documents:read", "documents:write"],
      ["Search", "search:read", undefined],
    ]);
  });
});

describe("typeText", () => {
  it.each([
    [{ type: "integer" }, "integer"],
    [{ type: ["string", "null"] }, "string or null"],
    [{ type: "string", format: "binary" }, "file"],
    [{ type: "array", items: { type: "string" } }, "list of strings"],
    [{ type: "array", items: ref("User") }, "list of objects"],
    [{ anyOf: [ref("User"), { type: "null" }] }, "object or null"],
    [{ type: "object", additionalProperties: { type: "integer" } }, "object: any key → integer"],
    [{}, "any"],
  ])("%j", (schema, want) => {
    expect(typeText(spec, schema)).toBe(want);
  });
});

describe("fieldRows", () => {
  it("lists nested fields under their parent and opens a recursive type once", () => {
    const rows = fieldRows(spec, ref("Document"));
    expect(rows.map((r) => `${"  ".repeat(r.depth)}${r.name}: ${r.type}`)).toEqual([
      "id: integer",
      "type: string or null",
      "created_by: object or null",
      "  name: string",
      "tags: list of strings",
      "readers: list of objects",
      "  name: string",
      "emojis: object: any key → string",
      "children: list of objects",
      "meta: any",
    ]);
    expect(new Set(rows.map((r) => r.key)).size).toBe(rows.length);
  });
  it("tells required fields, values and descriptions", () => {
    const [first, type, author] = fieldRows(spec, ref("Document"));
    expect(first?.required).toBe(true);
    expect(type?.values).toEqual(["documentation", "todo"]);
    expect(author).toMatchObject({ required: false, text: "null = deleted" });
  });
});

describe("parameterRow", () => {
  it("names the default", () => {
    const row = parameterRow(spec, {
      name: "limit",
      in: "query",
      description: "Items per page",
      schema: { type: "integer", default: 20 },
    });
    expect(row).toMatchObject({
      name: "limit",
      type: "integer",
      required: false,
      text: "Items per page (default `20`)",
    });
  });
});

describe("errors", () => {
  it("separates an endpoint's own codes from the usual ones", () => {
    expect(usualErrors(spec)).toEqual([
      { status: "404", code: "not_found", description: "It does not exist" },
    ]);
    expect(ownErrors(spec, endpoint("putDocument").operation)).toEqual([
      { status: "409", code: "version_conflict", description: "It changed" },
    ]);
    expect(ownErrors(spec, endpoint("deleteDocument").operation)).toEqual([]);
  });
});

describe("successAnswer", () => {
  it("finds the JSON body, the file or nothing", () => {
    expect(successAnswer(endpoint("putDocument").operation)).toEqual({
      status: "200",
      schema: ref("Document"),
      files: [],
    });
    expect(successAnswer(endpoint("publicFile").operation).files).toEqual(["*/*"]);
    expect(successAnswer(endpoint("deleteDocument").operation)).toEqual({
      status: "204",
      schema: undefined,
      files: [],
    });
  });
});

describe("curlExample", () => {
  it("sends what the endpoint requires", () => {
    expect(curlExample(spec, "https://docs.example.com", endpoint("putDocument"))).toBe(
      [
        "curl -X PUT 'https://docs.example.com/api/v1/documents/1'",
        '-H "Authorization: Bearer $BEDOCU_KEY"',
        "-H 'If-Match: 1'",
        "-H 'Content-Type: application/json'",
        `-d '{"title":"Example","content":"# Hello"}'`,
      ].join(" \\\n  "),
    );
    expect(curlExample(spec, "", endpoint("search"))).toContain("'/api/v1/search?q=backup'");
  });
  it("asks for a time range that is one", () => {
    const number = { type: "integer" };
    const e = {
      ...endpoint("search"),
      operation: op({
        parameters: [
          { name: "from", in: "query", required: true, description: "", schema: number },
          { name: "to", in: "query", required: true, description: "", schema: number },
        ],
      }),
    };
    expect(curlExample(spec, "", e)).toContain("?from=1766620800000&to=1766707200000'");
  });
  it("needs no key for a public file", () => {
    expect(curlExample(spec, "", endpoint("publicFile"))).toBe(
      "curl '/api/v1/public/shares/TOKEN/attachments/NAME' \\\n  -O",
    );
  });
});

describe("exampleBody", () => {
  it("falls back to the first field when none is required", () => {
    expect(
      exampleBody(spec, {
        type: "object",
        properties: { theme: { type: "string", enum: ["light", "dark"] }, size: {} },
      }),
    ).toEqual({ theme: "light" });
    expect(exampleBody(spec, {})).toEqual({});
  });
  it("does not rename the account of who pastes it", () => {
    const text = { type: "string" };
    expect(
      exampleBody(spec, {
        type: "object",
        properties: { username: text, email: text, display_name: text },
      }),
    ).toEqual({ display_name: "Example" });
  });
});

describe("shellQuote", () => {
  it("keeps quotes inside", () => {
    expect(shellQuote("it's")).toBe("'it'\\''s'");
  });
});
