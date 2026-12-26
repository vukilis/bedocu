import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import type { OpenApi } from "@/lib/api/openapi";
import { scopeRows, usualErrors } from "./api-docs";
import { Code, CodeBlock, Disclosure, InlineCode } from "./api-docs-ui";

/** What a guide section can use. */
interface GuideContext {
  spec: OpenApi;
  /** Address of this instance, without a trailing slash. */
  base: string;
}

interface GuideSection {
  title: string;
  body: (ctx: GuideContext) => ReactNode;
}

/** The guide, in order. A new topic is one more entry; the first starts open. */
const SECTIONS: GuideSection[] = [
  { title: "Getting started", body: GettingStarted },
  { title: "What a key may do", body: Scopes },
  { title: "Lists and pages", body: Pages },
  { title: "Times and fields", body: Formats },
  { title: "Saving notes", body: Saving },
  { title: "Errors", body: Errors },
  { title: "Limits", body: Limits },
  { title: "Apps for other people (OAuth)", body: OAuthApps },
  { title: "Webhooks", body: Webhooks },
  { title: "Plugins", body: Plugins },
];

export function ApiGuide(ctx: GuideContext) {
  return (
    <div className="flex flex-col divide-y rounded-lg border">
      {SECTIONS.map(({ title, body: Body }, i) => (
        <Disclosure
          key={title}
          defaultOpen={i === 0}
          title={<h3 className="font-medium text-sm">{title}</h3>}
        >
          <div className="flex flex-col gap-3 px-3 pt-1 pb-4 text-sm sm:pl-9">
            <Body {...ctx} />
          </div>
        </Disclosure>
      ))}
    </div>
  );
}

function GettingStarted({ base }: GuideContext) {
  return (
    <>
      <p>The API takes and answers JSON. All its addresses start with:</p>
      <CodeBlock code={`${base}/api/v1`} label="Copy address" />
      <p>
        Make a key in{" "}
        <Link
          to="/settings"
          search={{ tab: "api-keys" }}
          className="font-medium underline underline-offset-4"
        >
          API keys
        </Link>{" "}
        and send it with every request:
      </p>
      <CodeBlock
        code={`export BEDOCU_KEY='bdk_…'\n\ncurl -H "Authorization: Bearer $BEDOCU_KEY" \\\n  '${base}/api/v1/projects'`}
        label="Copy example"
      />
      <p className="text-muted-foreground">
        A key acts as you: it sees and changes only what you can. It never reaches Admin, your
        password or your sign-in methods. Use it in scripts and on servers; browsers don't let pages
        of other sites call the API.
      </p>
    </>
  );
}

function Scopes({ spec }: GuideContext) {
  return (
    <>
      <p>
        You pick the scopes when you make the key. A write scope includes reading. Each endpoint
        below names the scopes it needs; without them it answers <Code>403</Code>{" "}
        <Code>insufficient_scope</Code>.
      </p>
      <ul className="flex flex-col divide-y rounded-md border">
        {scopeRows(spec).map((r) => (
          <li
            key={r.resource}
            className="flex flex-col gap-1.5 px-3 py-2 sm:flex-row sm:items-center sm:justify-between sm:gap-4"
          >
            <span className="flex min-w-0 flex-col">
              <span>{r.label}</span>
              <span className="text-muted-foreground text-xs">{r.text}</span>
            </span>
            <span className="flex shrink-0 flex-wrap gap-1.5">
              {r.read && <Code>{r.read}</Code>}
              {r.write && <Code>{r.write}</Code>}
            </span>
          </li>
        ))}
      </ul>
    </>
  );
}

function Pages({ base }: GuideContext) {
  return (
    <>
      <p>
        A long list answers one page: <Code>items</Code> and <Code>next_cursor</Code>. Send the
        cursor back to get the next page, until it is <Code>null</Code>. <Code>limit</Code> sets the
        size of a page.
      </p>
      <CodeBlock
        code={`curl -H "Authorization: Bearer $BEDOCU_KEY" \\\n  '${base}/api/v1/projects/1/documents?limit=50&cursor=…'`}
        label="Copy example"
      />
    </>
  );
}

function Formats() {
  return (
    <ul className="flex list-disc flex-col gap-1.5 pl-4">
      <li>
        Times are unix time in milliseconds, in UTC: <Code>1766620800000</Code> is 25 December 2025.
      </li>
      <li>
        Field names are <Code>snake_case</Code>, bodies are JSON with{" "}
        <Code>Content-Type: application/json</Code>. Files are sent as a form with a{" "}
        <Code>file</Code> part.
      </li>
      <li>
        Notes are called <Code>documents</Code>; their content is Markdown.
      </li>
      <li>New versions of bedocu may add fields. Ignore the ones you don't know.</li>
    </ul>
  );
}

function Saving({ base }: GuideContext) {
  return (
    <>
      <p>
        Every note has a <Code>version</Code>. Read the note, change it, and send the version you
        read in <Code>If-Match</Code>, so nobody's work is overwritten:
      </p>
      <CodeBlock
        code={`curl -X PUT '${base}/api/v1/documents/1' \\\n  -H "Authorization: Bearer $BEDOCU_KEY" \\\n  -H 'If-Match: 3' \\\n  -H 'Content-Type: application/json' \\\n  -d '{"title":"Setup","content":"# Setup"}'`}
        label="Copy example"
      />
      <ul className="flex list-disc flex-col gap-1.5 pl-4">
        <li>
          <Code>200</Code>: saved. The answer has the new <Code>version</Code>.
        </li>
        <li>
          <Code>409</Code> <Code>version_conflict</Code>: someone saved it meanwhile.{" "}
          <Code>current</Code> in the answer is the note as it is now; apply your change to it and
          try again.
        </li>
        <li>
          <Code>423</Code> <Code>document_locked</Code>: someone has it open in the editor.{" "}
          <Code>lock</Code> says who and until when; try again later.
        </li>
        <li>
          <Code>428</Code> <Code>precondition_required</Code>: <Code>If-Match</Code> is missing.
        </li>
      </ul>
    </>
  );
}

function Errors({ spec }: GuideContext) {
  return (
    <>
      <p>
        Every error has the same shape. <Code>code</Code> stays the same between versions, so check
        that; <Code>message</Code> is for people.
      </p>
      <CodeBlock
        code={`{"error": {"code": "not_found", "message": "not found"}}`}
        label="Copy example"
      />
      <p>Any endpoint can answer these. Its own codes are listed with it.</p>
      <dl className="flex flex-col gap-2">
        {usualErrors(spec).map((e) => (
          <div key={e.code} className="grid gap-x-4 gap-y-0.5 sm:grid-cols-[17rem_1fr]">
            <dt className="flex flex-wrap items-center gap-1.5">
              <span className="font-mono text-xs">{e.status}</span>
              <Code>{e.code}</Code>
            </dt>
            <dd className="text-muted-foreground">
              <InlineCode text={e.description} />
            </dd>
          </div>
        ))}
      </dl>
    </>
  );
}

function Limits() {
  return (
    <ul className="flex list-disc flex-col gap-1.5 pl-4">
      <li>
        A key can make 600 requests per minute, an app 600 for each of its users. After that the
        answer is <Code>429</Code>, and <Code>Retry-After</Code> says how many seconds to wait.
      </li>
      <li>
        <Code>GET /api/v1/config</Code> tells how large notes, attachments and backups can be. A
        body that is too large answers <Code>413</Code>.
      </li>
    </ul>
  );
}

function OAuthApps({ base }: GuideContext) {
  return (
    <>
      <p>
        An API key is for your own scripts. An app that works for other people asks each of them
        with OAuth 2.0 instead: they see what it wants, and allow or deny it. An admin registers the
        app in Admin → Applications and gets a client ID and a client secret.
      </p>
      <ol className="flex list-decimal flex-col gap-1.5 pl-4">
        <li>
          Send the user's browser to <Code>{`${base}/oauth/authorize`}</Code> with{" "}
          <Code>response_type=code</Code>, <Code>client_id</Code>, <Code>redirect_uri</Code>,{" "}
          <Code>scope</Code>, <Code>state</Code>, <Code>code_challenge</Code> and{" "}
          <Code>code_challenge_method=S256</Code>.
        </li>
        <li>
          They come back to your redirect URI with a <Code>code</Code>. Check that{" "}
          <Code>state</Code> is yours.
        </li>
        <li>Trade the code for tokens from your server, within 10 minutes:</li>
      </ol>
      <CodeBlock
        code={`curl '${base}/api/v1/oauth/token' -u "$CLIENT_ID:$CLIENT_SECRET" \\\n  --data-urlencode grant_type=authorization_code \\\n  --data-urlencode "code=$CODE" \\\n  --data-urlencode "redirect_uri=$REDIRECT_URI" \\\n  --data-urlencode "code_verifier=$VERIFIER"`}
        label="Copy example"
      />
      <p>
        Send the <Code>access_token</Code> like an API key; it lasts an hour. Then trade the{" "}
        <Code>refresh_token</Code> for a new pair with <Code>grant_type=refresh_token</Code> and
        store both: every refresh token works once.
      </p>
      <p className="text-muted-foreground">
        OAuth libraries find all addresses at{" "}
        <Code>{`${base}/.well-known/oauth-authorization-server`}</Code>.
      </p>
    </>
  );
}

function Webhooks({ base }: GuideContext) {
  return (
    <>
      <p>
        A webhook tells your app when something changes, so it doesn't have to ask all the time. Add
        one in{" "}
        <Link
          to="/settings"
          search={{ tab: "webhooks" }}
          className="font-medium underline underline-offset-4"
        >
          Webhooks
        </Link>
        : bedocu then sends a <Code>POST</Code> request for every event you picked.
      </p>
      <CodeBlock
        code={`{"id":"1798226974427-42","type":"document.updated","time":1798226990565,\n "actor_id":2,"project_id":7,"document_id":128,"fields":["content"]}`}
        label="Copy example"
      />
      <p>
        It holds only ids and the names of changed fields. Read the rest with an API key, here from{" "}
        <Code>{`${base}/api/v1/documents/128`}</Code>.
      </p>
      <ul className="flex list-disc flex-col gap-1.5 pl-4">
        <li>
          Check <Code>X-Bedocu-Signature</Code> before you trust a request. It is{" "}
          <Code>sha256=</Code> and the hex HMAC-SHA256 of <Code>timestamp.body</Code> with your
          signing secret; the timestamp is in <Code>X-Bedocu-Timestamp</Code>.
        </li>
        <li>
          Answer with any <Code>2xx</Code> within 10 seconds and do slow work afterwards. Otherwise
          bedocu tries again, up to 8 times.
        </li>
        <li>
          An event can come twice or out of order. <Code>X-Bedocu-Delivery</Code> stays the same
          when it is repeated.
        </li>
      </ul>
    </>
  );
}

function Plugins() {
  return (
    <>
      <p>
        A plugin is a small program of your own that runs next to bedocu, not inside it. It puts the
        pieces of this page together:
      </p>
      <ul className="flex list-disc flex-col gap-1.5 pl-4">
        <li>a webhook tells it that something happened,</li>
        <li>an API key (or OAuth, for many users) lets it read and change notes,</li>
        <li>an embed or a link in a note shows its result, if the site is one bedocu can embed.</li>
      </ul>
      <p>
        Any language works. Give its key only the scopes it needs, so a mistake can't do much harm.
        The documentation has a complete example that posts changed notes to a chat.
      </p>
      <p>
        <a
          href="https://github.com/vukilis/bedocu/blob/main/DOCUMENTATION.md#plugins"
          target="_blank"
          rel="noopener noreferrer"
          className="font-medium underline underline-offset-4"
        >
          Plugin example
        </a>
      </p>
    </>
  );
}
