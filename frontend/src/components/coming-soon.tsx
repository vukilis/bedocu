import type { LucideIcon } from "lucide-react";
import { PageTitle } from "@/features/topnav/slot";

/** Placeholder for pages that later phases fill in. */
export function ComingSoon({
  title,
  description,
  icon: Icon,
}: {
  title: string;
  description: string;
  icon: LucideIcon;
}) {
  return (
    <>
      <PageTitle>{title}</PageTitle>
      <div className="mx-auto flex max-w-md flex-col items-center gap-3 px-6 py-20 text-center">
        <div className="flex size-12 items-center justify-center rounded-full bg-muted">
          <Icon className="size-6 text-muted-foreground" aria-hidden="true" />
        </div>
        <h2 className="font-semibold text-lg">{title}</h2>
        <p className="text-muted-foreground text-sm">{description}</p>
        <p className="text-muted-foreground text-xs">Coming soon.</p>
      </div>
    </>
  );
}
