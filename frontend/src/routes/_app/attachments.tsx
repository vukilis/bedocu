import { createFileRoute } from "@tanstack/react-router";
import { PaperclipIcon } from "lucide-react";
import { ComingSoon } from "@/components/coming-soon";

export const Route = createFileRoute("/_app/attachments")({
  component: () => (
    <ComingSoon
      title="Attachments"
      icon={PaperclipIcon}
      description="Every file attached to the documents you can read."
    />
  ),
});
