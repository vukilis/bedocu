import { createFileRoute } from "@tanstack/react-router";
import { ArchiveIcon } from "lucide-react";
import { ComingSoon } from "@/components/coming-soon";

export const Route = createFileRoute("/_app/archive")({
  component: () => (
    <ComingSoon
      title="Archive"
      icon={ArchiveIcon}
      description="Archived documents you can restore or delete for good."
    />
  ),
});
