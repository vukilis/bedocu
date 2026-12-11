import { cn } from "@/lib/utils";

/**
 * The bedocu mark (same shape as public/favicon.svg), in theme colors: a lowercase
 * "b" whose bowl is a page with a folded corner and two lines of text.
 */
export function Logo({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" aria-hidden="true" className={cn("size-6 shrink-0", className)}>
      <rect width="32" height="32" rx="7" className="fill-primary" />
      <g transform="translate(16 16) scale(1.25) translate(-16 -16)">
        <path
          fillRule="evenodd"
          d="M8 6.5A1.5 1.5 0 0 1 9.5 5h1A1.5 1.5 0 0 1 12 6.5V12h7v5h5v8.5a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 8 25.5zM12 17h4v2h-4zM12 21h8v2h-8z"
          className="fill-primary-foreground"
        />
        <path d="M19 12l5 5h-5z" className="fill-primary-foreground/60" />
      </g>
    </svg>
  );
}
