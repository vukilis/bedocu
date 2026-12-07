import { ExternalLinkIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Logo } from "@/components/logo";
import { Card, CardContent } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { PageTitle } from "@/features/topnav/slot";
import { useAbout } from "@/lib/api/about";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import { formatDateTime } from "@/lib/datetime";

const REPO_URL = "https://github.com/vukilis/bedocu";

const LINKS = [
  { label: "Source code", href: REPO_URL },
  { label: "Report an issue", href: `${REPO_URL}/issues` },
  { label: "Releases", href: `${REPO_URL}/releases` },
] as const;

/** Version and build of the running server, and project links. */
export function AboutPage() {
  const about = useAbout();
  const prefs = usePreferences().data;
  const built = about.data ? Date.parse(about.data.build_date) : Number.NaN;

  return (
    <>
      <PageTitle>About</PageTitle>
      <div className="mx-auto flex w-full max-w-xl flex-col gap-6 p-4 sm:p-6">
        <div className="flex items-center gap-3 pt-4">
          <Logo className="size-12" />
          <div>
            <h2 className="font-semibold text-2xl">bedocu</h2>
            <p className="text-muted-foreground text-sm">
              Self-hosted project documentation in Markdown.
            </p>
          </div>
        </div>

        <Card>
          <CardContent>
            {about.isPending ? (
              <div className="flex flex-col gap-2">
                <Skeleton className="h-5" />
                <Skeleton className="h-5" />
                <Skeleton className="h-5" />
              </div>
            ) : about.isError ? (
              <p className="text-destructive text-sm" role="alert">
                {apiErrorMessage(about.error, "Could not load the version information.")}
              </p>
            ) : (
              <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 text-sm">
                <Row label="Version">{about.data.version}</Row>
                <Row label="Built">
                  {Number.isNaN(built) ? about.data.build_date : formatDateTime(built, prefs)}
                </Row>
                <Row label="Go">{about.data.go_version}</Row>
                <Row label="Platform">
                  {about.data.os}/{about.data.arch}
                </Row>
              </dl>
            )}
          </CardContent>
        </Card>

        <ul className="flex flex-wrap gap-x-6 gap-y-2 text-sm">
          {LINKS.map((l) => (
            <li key={l.href}>
              <a
                href={l.href}
                target="_blank"
                rel="noreferrer noopener"
                className="inline-flex items-center gap-1 underline-offset-4 hover:underline"
              >
                {l.label} <ExternalLinkIcon className="size-3.5" aria-hidden="true" />
              </a>
            </li>
          ))}
        </ul>
      </div>
    </>
  );
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="break-all font-mono">{children}</dd>
    </>
  );
}
