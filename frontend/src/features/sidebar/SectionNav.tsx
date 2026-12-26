import { Link, useRouterState } from "@tanstack/react-router";
import { ArrowLeftIcon, type LucideIcon, SettingsIcon, ShieldIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { useMe } from "@/lib/api/auth";
import { ADMIN_ICONS, SETTINGS_ICONS } from "./section-icons";
import {
  ADMIN_SECTIONS,
  type AdminTab,
  SETTINGS_FOOTER_TAB,
  SETTINGS_NAV,
  SETTINGS_SECTIONS,
  type SettingsTab,
} from "./sections";
import { useSidebarPrefs } from "./sidebar-prefs";

const rowClass =
  "flex h-(--sidebar-head) items-center gap-2 rounded-md px-2 text-muted-foreground text-sm outline-none hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring data-[current=true]:bg-sidebar-accent data-[current=true]:font-medium data-[current=true]:text-sidebar-accent-foreground [&_svg]:size-4 [&_svg]:shrink-0";

const groupLabelClass =
  "mb-1 px-2 font-medium text-[0.7rem] text-muted-foreground uppercase tracking-wide";

const SETTINGS_LABEL = new Map<string, string>(SETTINGS_SECTIONS.map((s) => [s.value, s.label]));

/**
 * The sidebar's body on /settings and /admin: a way back to the notes, the
 * section groups instead of the project tree and, for admins, a footer
 * button that jumps between Settings and Admin.
 */
export function SectionNav({ area }: { area: "settings" | "admin" }) {
  const tab = useRouterState({
    select: (s) => (s.location.search as { tab?: string }).tab,
  });
  const { density } = useSidebarPrefs();
  const isAdmin = useMe().data?.is_admin === true;

  return (
    <>
      <div data-density={density} className="min-h-0 flex-1 overflow-y-auto overscroll-contain">
        <div className="border-b px-2 py-2">
          <Link to="/" className={rowClass}>
            <ArrowLeftIcon /> <span className="truncate">Back to notes</span>
          </Link>
        </div>
        {area === "settings" ? (
          <SettingsGroups tab={tab} />
        ) : (
          <Group label="Admin">
            {ADMIN_SECTIONS.map(({ value, label }, i) => (
              <li key={value}>
                <TabLink
                  to="/admin"
                  tab={value}
                  isDefault={i === 0}
                  current={value === (tab ?? ADMIN_SECTIONS[0].value)}
                  icon={ADMIN_ICONS[value]}
                  label={label}
                />
              </li>
            ))}
          </Group>
        )}
      </div>
      {isAdmin && (
        <div className="shrink-0 border-t p-2">
          <Button asChild variant="outline" className="w-full justify-start">
            {area === "settings" ? (
              <Link to="/admin">
                <ShieldIcon /> Admin panel
              </Link>
            ) : (
              <Link to="/settings">
                <SettingsIcon /> Settings
              </Link>
            )}
          </Button>
        </div>
      )}
    </>
  );
}

/** Settings, Content and About. `tab` is the current `?tab=`. */
function SettingsGroups({ tab }: { tab: string | undefined }) {
  const defaultTab = SETTINGS_SECTIONS[0].value;
  const active = tab ?? defaultTab;
  const link = (t: SettingsTab) => (
    <TabLink
      to="/settings"
      tab={t}
      isDefault={t === defaultTab}
      current={t === active}
      icon={SETTINGS_ICONS[t]}
      label={SETTINGS_LABEL.get(t) ?? t}
    />
  );

  return (
    <>
      {SETTINGS_NAV.map((g, i) => (
        <Group key={g.label} label={g.label} separated={i > 0}>
          {g.tabs.map((t) => (
            <li key={t}>{link(t)}</li>
          ))}
        </Group>
      ))}
      <div className="border-t px-2 py-2">{link(SETTINGS_FOOTER_TAB)}</div>
    </>
  );
}

function Group({
  label,
  separated,
  children,
}: {
  label: string;
  separated?: boolean;
  children: ReactNode;
}) {
  return (
    <nav aria-label={label} className={separated ? "border-t px-2 py-2" : "px-2 py-2"}>
      <p className={groupLabelClass}>{label}</p>
      <ul className="flex flex-col gap-(--sidebar-gap)">{children}</ul>
    </nav>
  );
}

function TabLink({
  to,
  tab,
  isDefault,
  current,
  icon: Icon,
  label,
}: {
  to: "/settings" | "/admin";
  tab: SettingsTab | AdminTab;
  isDefault: boolean;
  current: boolean;
  icon: LucideIcon;
  label: string;
}) {
  return (
    <Link
      to={to}
      // The callers pair each tab with its own page; the types can't say so.
      search={(isDefault ? {} : { tab }) as { tab?: SettingsTab & AdminTab }}
      replace
      // The default match is a search subset, so the default tab (empty
      // search) would match every tab.
      activeOptions={{ exact: true }}
      aria-current={current ? "page" : undefined}
      data-current={current}
      className={rowClass}
    >
      <Icon /> <span className="truncate">{label}</span>
    </Link>
  );
}
