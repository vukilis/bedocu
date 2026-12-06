import { cn } from "@/lib/utils";

/** The bedocu mark (same shape as public/favicon.svg), in theme colors. */
export function Logo({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" aria-hidden="true" className={cn("size-6 shrink-0", className)}>
      <rect width="32" height="32" rx="6" className="fill-primary" />
      <path d="M10 7h8l5 5v13H10z" className="fill-primary-foreground" />
      <path d="M18 7v5h5" className="fill-primary-foreground/60" />
    </svg>
  );
}
