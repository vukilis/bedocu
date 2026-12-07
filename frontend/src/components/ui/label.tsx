import { cn } from "cn";
// Subpath import, not the "radix-ui" barrel: the login page uses this
// component, and build/chunks.ts can only see through subpaths which
// primitives a cold-loaded route needs.
import * as LabelPrimitive from "radix-ui/label";
import type * as React from "react";

function Label({ className, ...props }: React.ComponentProps<typeof LabelPrimitive.Root>) {
  return (
    <LabelPrimitive.Root
      data-slot="label"
      className={cn(
        "flex items-center gap-2 text-sm leading-none font-medium select-none group-data-[disabled=true]:pointer-events-none group-data-[disabled=true]:opacity-50 peer-disabled:cursor-not-allowed peer-disabled:opacity-50",
        className,
      )}
      {...props}
    />
  );
}

export { Label };
