import { useId } from "react";
import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import type { NotifyMode, Preferences, PreferencesPatch } from "@/lib/api/types";
import { CheckRow, Section } from "./pref-ui";

const KINDS = [
  {
    key: "notify_mention",
    label: "Mentions",
    hint: "Someone writes @you in a note.",
  },
  {
    key: "notify_change",
    label: "Followed-note changes",
    hint: "A note you follow is edited.",
  },
] as const;

/**
 * Per kind: in-app on or off (notify_mention / notify_change). Digest and
 * email are shown disabled ("Soon"; email comes with the v5 mailer).
 */
export function NotificationSettings({
  prefs,
  save,
}: {
  prefs: Preferences;
  save: (patch: PreferencesPatch) => void;
}) {
  const id = useId();
  return (
    <Section
      title="Notifications"
      description="What the bell in the top bar tells you about, and how."
    >
      <div className="overflow-x-auto py-3">
        <table className="w-full text-sm">
          <thead>
            <tr className="text-left text-muted-foreground text-xs">
              <th className="pb-2 font-normal">Notify me about</th>
              <th className="w-20 pb-2 text-center font-normal">In-app</th>
              <th className="w-20 pb-2 text-center font-normal">
                Digest <SoonBadge />
              </th>
              <th className="w-20 pb-2 text-center font-normal">
                Email <SoonBadge />
              </th>
            </tr>
          </thead>
          <tbody>
            {KINDS.map((k) => {
              const inApp = prefs[k.key] !== "off";
              return (
                <tr key={k.key} className="border-t">
                  <th scope="row" className="py-2 text-left font-normal">
                    <span className="font-medium">{k.label}</span>
                    <span className="block text-muted-foreground text-xs">{k.hint}</span>
                  </th>
                  <td className="py-2 text-center">
                    <Checkbox
                      id={`${id}-${k.key}`}
                      checked={inApp}
                      aria-label={`${k.label}: in-app`}
                      onCheckedChange={(c) => {
                        const mode: NotifyMode = c === true ? "in_app" : "off";
                        save({ [k.key]: mode });
                      }}
                    />
                  </td>
                  <td className="py-2 text-center">
                    <Checkbox disabled aria-label={`${k.label}: digest (coming soon)`} />
                  </td>
                  <td className="py-2 text-center">
                    <Checkbox disabled aria-label={`${k.label}: email (coming soon)`} />
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <CheckRow
        id={`${id}-silent`}
        label="Silent mode"
        hint="Notifications still arrive in the bell's list, but without the red badge. Whatever arrives while silent mode is on stays quiet after you turn it off."
        checked={prefs.silent_notifications}
        onChange={(c) => save({ silent_notifications: c })}
      />
    </Section>
  );
}

function SoonBadge() {
  return (
    <Badge variant="secondary" className="ml-1 px-1 py-0 text-[10px]">
      Soon
    </Badge>
  );
}
