import { createFileRoute } from "@tanstack/react-router";
import { SettingsIcon } from "lucide-react";
import { ComingSoon } from "@/components/coming-soon";

export const Route = createFileRoute("/_app/settings")({
  component: () => (
    <ComingSoon
      title="Settings"
      icon={SettingsIcon}
      description="Profile, password, avatar, sessions and display preferences."
    />
  ),
});
