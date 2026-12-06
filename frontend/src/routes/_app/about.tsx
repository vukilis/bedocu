import { createFileRoute } from "@tanstack/react-router";
import { InfoIcon } from "lucide-react";
import { ComingSoon } from "@/components/coming-soon";

export const Route = createFileRoute("/_app/about")({
  component: () => (
    <ComingSoon
      title="About"
      icon={InfoIcon}
      description="bedocu — self-hosted Markdown documentation. Version and license details will show here."
    />
  ),
});
