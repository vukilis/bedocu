import { CoffeeIcon, ExternalLinkIcon, HandHeartIcon, HeartIcon, WalletIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Logo } from "@/components/logo";
import { Card, CardContent } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { useAbout } from "@/lib/api/about";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import { formatDateTime } from "@/lib/datetime";

const AUTHOR = "vukilis";
const AUTHOR_URL = `https://github.com/${AUTHOR}`;
const REPO_URL = `${AUTHOR_URL}/bedocu`;

const LINKS = [
  { label: "Source code", href: REPO_URL },
  { label: "Report an issue", href: `${REPO_URL}/issues` },
  { label: "Releases", href: `${REPO_URL}/releases` },
  { label: "Package", href: `${REPO_URL}/pkgs/container/bedocu` },
] as const;

// Plain links only: no third-party scripts, buttons or images (AGENTS.md v4.0.0).
const SPONSORS = [
  { label: "GitHub Sponsors", href: `https://github.com/sponsors/${AUTHOR}`, icon: HeartIcon },
  { label: "Ko-fi", href: "https://ko-fi.com/vukilis", icon: CoffeeIcon },
  { label: "Buy Me a Coffee", href: "https://buymeacoffee.com/vukilis", icon: HandHeartIcon },
  { label: "PayPal", href: "https://paypal.me/vuklekic", icon: WalletIcon },
] as const;

/** App description, version and build of the running server, and project links. */
export function AboutPage() {
  const about = useAbout();
  const prefs = usePreferences().data;
  const built = about.data ? Date.parse(about.data.build_date) : Number.NaN;

  return (
    <div className="flex flex-col gap-6">
      <div className="flex items-center gap-3 pt-4">
        <Logo className="size-12" />
        <div>
          <h2 className="font-semibold text-2xl">BeDocu</h2>
          <p className="text-muted-foreground text-sm">
            Self-hosted project documentation in Markdown.
          </p>
        </div>
      </div>

      <p className="text-sm leading-relaxed">
        BeDocu keeps your team's documentation in one place. Notes are written in Markdown with a
        live preview, grouped into projects and folders, and saved as plain <code>.md</code> files
        you can back up or move anywhere. Version history, full-text search, roles with per-project
        access and read-only share links come built in, all in a single lightweight container.
      </p>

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
              <Row label="Version">
                {/^v\d+\.\d+\.\d+$/.test(about.data.version) ? (
                  <a
                    href={`${REPO_URL}/releases/tag/${about.data.version}`}
                    target="_blank"
                    rel="noreferrer noopener"
                    className="underline-offset-4 hover:underline"
                  >
                    {about.data.version}
                  </a>
                ) : (
                  about.data.version
                )}
              </Row>
              <Row label="Built">
                {Number.isNaN(built) ? about.data.build_date : formatDateTime(built, prefs)}
              </Row>
              <Row label="Platform">
                {about.data.os}/{about.data.arch}
              </Row>
              <Row label="Author">
                <a
                  href={AUTHOR_URL}
                  target="_blank"
                  rel="noreferrer noopener"
                  className="underline-offset-4 hover:underline"
                >
                  {AUTHOR}
                </a>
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

      <section aria-labelledby="about-support" className="flex flex-col gap-2">
        <h3 id="about-support" className="font-semibold text-base">
          Support BeDocu
        </h3>
        <p className="text-muted-foreground text-sm">
          BeDocu is free and open source. If it helps you, you can support its development.
        </p>
        <ul className="flex flex-wrap gap-2">
          {SPONSORS.map((s) => (
            <li key={s.href}>
              <a
                href={s.href}
                target="_blank"
                rel="noopener noreferrer"
                className="inline-flex h-8 items-center gap-1.5 rounded-md border px-3 text-sm outline-none transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring"
              >
                <s.icon className="size-4" aria-hidden="true" /> {s.label}
              </a>
            </li>
          ))}
        </ul>
      </section>
    </div>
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
