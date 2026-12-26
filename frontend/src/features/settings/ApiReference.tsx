import { SearchIcon } from "lucide-react";
import { type ReactNode, useDeferredValue, useMemo, useState } from "react";
import { Input } from "@/components/ui/input";
import type { OpenApi } from "@/lib/api/openapi";
import {
  curlExample,
  type Endpoint,
  type EndpointGroup,
  endpointGroups,
  type FieldRow,
  fieldRows,
  filterGroups,
  ownErrors,
  parameterRow,
  successAnswer,
  typeText,
} from "./api-docs";
import { Code, CodeBlock, Disclosure, InlineCode } from "./api-docs-ui";

/** Every endpoint of openapi.json by resource, with a filter. */
export function ApiReference({ spec, base }: { spec: OpenApi; base: string }) {
  const [filter, setFilter] = useState("");
  const deferred = useDeferredValue(filter);
  const groups = useMemo(() => endpointGroups(spec), [spec]);
  const shown = useMemo(() => filterGroups(groups, deferred), [groups, deferred]);
  const filtering = deferred.trim() !== "";
  const count = shown.reduce((n, g) => n + g.endpoints.length, 0);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <div className="relative min-w-0 flex-1 sm:max-w-sm">
          <SearchIcon
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            type="search"
            className="pl-8"
            placeholder="Filter, e.g. documents move"
            aria-label="Filter endpoints"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
          />
        </div>
        <span role="status" className="text-muted-foreground text-sm">
          {count} {count === 1 ? "endpoint" : "endpoints"}
        </span>
      </div>
      {shown.length === 0 ? (
        <p className="text-muted-foreground text-sm">No endpoint matches “{deferred.trim()}”.</p>
      ) : (
        <div className="flex flex-col divide-y rounded-lg border">
          {shown.map((g) =>
            // While filtering every match shows, so nothing has to be opened.
            filtering ? (
              <section key={`${g.resource}-found`} className="pt-3">
                <div className="px-3 pb-1">
                  <GroupTitle group={g} />
                </div>
                <EndpointList spec={spec} base={base} group={g} />
              </section>
            ) : (
              <Disclosure key={g.resource} title={<GroupTitle group={g} />}>
                <EndpointList spec={spec} base={base} group={g} />
              </Disclosure>
            ),
          )}
        </div>
      )}
    </div>
  );
}

function GroupTitle({ group: g }: { group: EndpointGroup }) {
  return (
    <div className="flex items-start gap-3">
      <div className="min-w-0 flex-1">
        <h3 className="font-medium text-sm">{g.label}</h3>
        <p className="text-muted-foreground text-xs">{g.text}</p>
      </div>
      <span className="text-muted-foreground text-xs tabular-nums">{g.endpoints.length}</span>
    </div>
  );
}

function EndpointList({
  spec,
  base,
  group,
}: {
  spec: OpenApi;
  base: string;
  group: EndpointGroup;
}) {
  return (
    <ul className="flex flex-col divide-y border-t bg-muted/20">
      {group.endpoints.map((e) => (
        <li key={e.id}>
          <Disclosure title={<EndpointTitle endpoint={e} />}>
            <EndpointDetails spec={spec} base={base} endpoint={e} />
          </Disclosure>
        </li>
      ))}
    </ul>
  );
}

const METHOD_COLOR: Record<string, string> = {
  GET: "bg-sky-500/15 text-sky-800 dark:text-sky-300",
  POST: "bg-emerald-500/15 text-emerald-800 dark:text-emerald-300",
  PUT: "bg-amber-500/15 text-amber-800 dark:text-amber-300",
  PATCH: "bg-amber-500/15 text-amber-800 dark:text-amber-300",
  DELETE: "bg-red-500/15 text-red-800 dark:text-red-300",
};

function EndpointTitle({ endpoint: e }: { endpoint: Endpoint }) {
  return (
    <div className="flex flex-col gap-0.5 sm:flex-row sm:gap-3">
      <span
        className={`mt-px w-16 shrink-0 self-start rounded px-1.5 py-0.5 text-center font-medium font-mono text-xs ${METHOD_COLOR[e.method] ?? "bg-muted"}`}
      >
        {e.method}
      </span>
      <div className="min-w-0 flex-1">
        <div className="font-mono text-[0.8125rem] leading-5 [overflow-wrap:anywhere]">
          {e.path.replace("/api/v1", "")}
        </div>
        <div className="text-muted-foreground text-sm">{e.summary}</div>
      </div>
    </div>
  );
}

function EndpointDetails({
  spec,
  base,
  endpoint: e,
}: {
  spec: OpenApi;
  base: string;
  endpoint: Endpoint;
}) {
  const body = e.operation.requestBody;
  const [bodyType, bodyContent] = Object.entries(body?.content ?? {})[0] ?? [];
  const answer = successAnswer(e.operation);
  const params = (e.operation.parameters ?? []).map((p) => ({ p, row: parameterRow(spec, p) }));
  const errors = ownErrors(spec, e.operation);
  const inPart = (where: string) => params.filter(({ p }) => p.in === where).map(({ row }) => row);
  const bodyRows = bodyContent && !body?.description ? fieldRows(spec, bodyContent.schema) : [];
  const answerRows = answer.schema ? fieldRows(spec, answer.schema) : [];

  return (
    <div className="flex flex-col gap-4 px-3 pt-1 pb-5 text-sm sm:pl-9">
      {e.details.map((text) => (
        <p key={text}>
          <InlineCode text={text} />
        </p>
      ))}
      <p className="flex flex-wrap items-center gap-1.5">
        {e.scopes.length === 0 ? (
          "Works without an API key."
        ) : (
          <>
            {e.scopes.length === 1 ? "Needs the scope" : "Needs the scopes"}
            {e.scopes.map((s) => (
              <Code key={s}>{s}</Code>
            ))}
          </>
        )}
      </p>
      <Part title="Example">
        <CodeBlock code={curlExample(spec, base, e)} label="Copy example" />
      </Part>
      <Part title="In the path">
        <Fields rows={inPart("path")} />
      </Part>
      <Part title="Query">
        <Fields rows={inPart("query")} marks />
      </Part>
      <Part title="Headers">
        <Fields rows={inPart("header")} marks />
      </Part>
      {bodyType && (
        <Part title="Body" hint={bodyType}>
          {body?.description && <p>{body.description}</p>}
          <Fields rows={bodyRows} marks />
        </Part>
      )}
      <Part title="Answer" hint={[answer.status, ...answer.files].join(" ")}>
        {answerRows.length > 0 ? (
          <Fields rows={answerRows} />
        ) : (
          <p className="text-muted-foreground">
            {answer.files.length > 0
              ? "The file itself."
              : answer.schema
                ? typeText(spec, answer.schema) === "any"
                  ? "JSON."
                  : typeText(spec, answer.schema)
                : "No content."}
          </p>
        )}
      </Part>
      {errors.length > 0 && (
        <Part title="Errors" hint="besides the usual ones">
          <ul className="flex flex-col gap-1.5">
            {errors.map((err) => (
              <li key={err.code}>
                <span className="font-mono text-xs">{err.status}</span> <Code>{err.code}</Code>{" "}
                <span className="text-muted-foreground">
                  <InlineCode text={err.description} />
                </span>
              </li>
            ))}
          </ul>
        </Part>
      )}
    </div>
  );
}

/** A titled part of an endpoint; nothing when its list of fields is empty. */
function Part({ title, hint, children }: { title: string; hint?: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2 has-[>ul:empty]:hidden">
      <h4 className="flex flex-wrap items-baseline gap-2 font-medium">
        {title}
        {hint && <span className="font-normal text-muted-foreground text-xs">{hint}</span>}
      </h4>
      {children}
    </section>
  );
}

/** Field rows; `marks` tells required fields (in answers all are there, bar the optional ones). */
function Fields({ rows, marks = false }: { rows: FieldRow[]; marks?: boolean }) {
  return (
    <ul className="flex flex-col gap-1.5">
      {rows.map((r) => (
        <li key={r.key} className="grid gap-x-4 sm:grid-cols-[17rem_1fr]">
          <div
            className={`min-w-0 [overflow-wrap:anywhere] ${r.depth > 0 ? "border-l pl-3" : ""}`}
            style={r.depth > 1 ? { marginLeft: `${(r.depth - 1) * 0.75}rem` } : undefined}
          >
            <span className="font-mono text-[0.8125rem]">{r.name}</span>{" "}
            <span className="text-muted-foreground text-xs">
              {r.type}
              {marks && r.required && " · required"}
              {!marks && !r.required && " · optional"}
            </span>
          </div>
          <div className={`min-w-0 ${r.depth > 0 ? "max-sm:pl-3" : ""}`}>
            {r.text && (
              <div className="text-muted-foreground">
                <InlineCode text={r.text} />
              </div>
            )}
            {r.values.length > 0 && (
              <div className="flex flex-wrap gap-1 py-0.5">
                {r.values.map((v) => (
                  <Code key={v}>{v === "" ? '""' : v}</Code>
                ))}
              </div>
            )}
          </div>
        </li>
      ))}
    </ul>
  );
}
