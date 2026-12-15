// Shared shell of the cold sign-in pages (/login, /login/magic). Everything
// here must import lucide icons and Radix primitives by subpath, so these
// pages don't pull in the app shell's chunk groups (build/chunks.ts).
import CircleAlertIcon from "lucide-react/icons/circle-alert";
import type { ReactNode } from "react";
import { Logo } from "@/components/logo";
import { PublicThemeSync } from "@/features/theme/theme-provider";

/**
 * What the app is: the fixed line under the name on the login page (same text
 * as prefs.DefaultBrandDescription in Go). The login page's logo (the
 * built-in mark) and description are not editable; users change their own
 * inside the app. Its colours follow the user's palette (PublicThemeSync).
 */
const APP_DESCRIPTION =
  "BeDocu is a self-hosted web app for writing project documentation in Markdown";

/** Soft glow and dot grid behind the brand, in the accent colour. */
function Backdrop() {
  return (
    <div aria-hidden="true" className="pointer-events-none absolute inset-0 overflow-hidden">
      <div className="absolute -top-1/4 -left-1/4 size-[70vmax] rounded-full bg-primary/[0.07] blur-3xl" />
      <div className="absolute -right-1/4 -bottom-1/3 size-[55vmax] rounded-full bg-primary/[0.05] blur-3xl" />
      <div className="absolute inset-0 bg-[radial-gradient(var(--color-foreground)_1px,transparent_1px)] [mask-image:radial-gradient(ellipse_at_center,black_20%,transparent_75%)] bg-size-[22px_22px] opacity-[0.07]" />
    </div>
  );
}

function VersionBadge({ version }: { version?: string }) {
  if (!version) return null;
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full border bg-background/60 px-2.5 py-0.5 font-medium font-mono text-muted-foreground text-xs backdrop-blur">
      <span className="size-1.5 rounded-full bg-emerald-500" />
      {version}
    </span>
  );
}

/** An inline error on the sign-in pages. */
export function FormAlert({ children }: { children: ReactNode }) {
  return (
    <p
      role="alert"
      className="flex items-start gap-2 rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-destructive text-sm"
    >
      <CircleAlertIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
      <span>{children}</span>
    </p>
  );
}

export function LoginLayout({
  version,
  title = "Welcome back",
  subtitle = "Sign in to your account to continue.",
  children,
}: {
  version?: string;
  title?: string;
  subtitle?: string;
  children: ReactNode;
}) {
  return (
    <main className="relative grid min-h-svh bg-background lg:grid-cols-[1.1fr_1fr]">
      <PublicThemeSync keepPersonal />

      {/* Brand panel: the logo, name and description, side by side with the form on lg+. */}
      <section className="relative flex flex-col items-center justify-center overflow-hidden border-b px-6 pt-14 pb-10 text-center lg:border-r lg:border-b-0 lg:bg-muted/30 lg:px-16 lg:py-16">
        <Backdrop />
        <div className="relative flex max-w-md flex-col items-center">
          <div className="relative">
            <div
              aria-hidden="true"
              className="absolute inset-0 scale-125 rounded-[28%] bg-primary/25 blur-2xl"
            />
            <div className="relative rounded-[26%] bg-background/70 p-3 shadow-lg ring-1 ring-border backdrop-blur lg:p-4">
              <Logo className="size-16 rounded-[22%] lg:size-24" />
            </div>
          </div>
          <h1 className="mt-6 break-words font-semibold text-3xl tracking-tight lg:mt-8 lg:text-5xl">
            BeDocu
          </h1>
          <p className="mt-3 whitespace-pre-line break-words text-muted-foreground lg:mt-4 lg:text-lg lg:leading-relaxed">
            {APP_DESCRIPTION}
          </p>
        </div>
        <div className="relative mt-8 hidden lg:absolute lg:bottom-8 lg:block">
          <VersionBadge version={version} />
        </div>
      </section>

      {/* Sign-in form. */}
      <section className="relative flex flex-col items-center justify-center px-6 py-10 lg:px-16">
        <div className="w-full max-w-sm">
          <div className="mb-8">
            <h2 className="font-semibold text-2xl tracking-tight">{title}</h2>
            <p className="mt-1.5 text-muted-foreground text-sm">{subtitle}</p>
          </div>

          {children}
        </div>

        <footer className="mt-12 flex items-center gap-2 text-muted-foreground text-xs lg:absolute lg:bottom-8 lg:mt-0">
          <span className="lg:hidden">
            <VersionBadge version={version} />
          </span>
          <span>Self-hosted · Markdown documentation</span>
        </footer>
      </section>
    </main>
  );
}
