import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import {
  BellOffIcon,
  BookOpenIcon,
  BugIcon,
  ChevronDownIcon,
  CircleHelpIcon,
  InfoIcon,
  KeyboardIcon,
  LogOutIcon,
  MonitorIcon,
  MoonIcon,
  PaletteIcon,
  SettingsIcon,
  ShieldIcon,
  SparklesIcon,
  SunIcon,
} from "lucide-react";
import { useId, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Switch } from "@/components/ui/switch";
import {
  PanelAction,
  PanelGroupLabel,
  PanelLink,
  PanelSeparator,
} from "@/features/documents/PanelSheet";
import { applyBranding, DEFAULT_BRAND_NAME } from "@/features/theme/appearance";
import { COLOR_THEMES, isColorTheme } from "@/features/theme/palettes";
import { isTheme } from "@/features/theme/theme";
import { useThemePreference } from "@/features/theme/theme-provider";
import { aboutQueryOptions } from "@/lib/api/about";
import { useLogout } from "@/lib/api/auth";
import { usePreferences, useUpdatePreferences } from "@/lib/api/preferences";
import type { PreferencesPatch, User } from "@/lib/api/types";
import { DOCS_URL, ISSUES_URL, releaseUrl } from "@/lib/project-links";
import { formatCombo } from "@/lib/shortcuts";
import { DESKTOP_QUERY, useMediaQuery } from "@/lib/use-media-query";
import { useShortcuts } from "@/lib/use-shortcuts";
import { cn } from "@/lib/utils";
import { openShortcutsHelp } from "./shortcuts-help";
import { UserAvatar } from "./UserAvatar";

// No icons here: the radio indicator takes the icon column, so the labels
// line up with the items above.
const themeOptions = [
  { value: "light", label: "Light", Icon: SunIcon },
  { value: "dark", label: "Dark", Icon: MoonIcon },
  { value: "system", label: "System", Icon: MonitorIcon },
] as const;

const onThemeError = () => toast.error("Could not save the theme.");
const onPrefError = () => toast.error("Could not save the setting.");

/** Keep a menu open on select, so the change can be seen and undone. */
const keepOpen = (e: Event) => e.preventDefault();

/**
 * Avatar + username + chevron; opens Settings, Admin (admins), keyboard
 * shortcuts, Do not disturb (silent notifications), theme, colour theme,
 * Help & about and Logout. Archive, Attachments and About live in the
 * Settings sidebar. A dropdown from md up, a panel from the right on phones.
 */
export function UserMenu({ user }: { user: User }) {
  const navigate = useNavigate();
  const logout = useLogout();
  const { theme, setTheme } = useThemePreference({ onError: onThemeError });
  const desktop = useMediaQuery(DESKTOP_QUERY);
  const [panelOpen, setPanelOpen] = useState(false);
  const [menuOpen, setMenuOpen] = useState(false);
  const themeLabelId = useId();
  const paletteLabelId = useId();
  const dndId = useId();
  const prefs = usePreferences().data;
  const update = useUpdatePreferences();
  const shortcuts = useShortcuts();
  // The version for Help & about, fetched once the menu is first opened.
  const version = useQuery({ ...aboutQueryOptions, enabled: menuOpen || panelOpen }).data?.version;

  const savePref = (patch: PreferencesPatch) => update.mutate(patch, { onError: onPrefError });
  const silent = prefs?.silent_notifications ?? false;
  const palette = prefs?.color_theme;
  const onPalette = (v: string) => {
    if (isColorTheme(v) && v !== palette) savePref({ color_theme: v });
  };

  const onTheme = (v: string) => {
    if (isTheme(v) && v !== theme) setTheme(v);
  };
  const onLogout = () =>
    logout.mutate(undefined, {
      onSettled: () => {
        // Forget the personal branding; the login page shows the built-in one.
        applyBranding({ name: DEFAULT_BRAND_NAME, logoUrl: null });
        navigate({ to: "/login", search: {}, replace: true });
      },
    });

  const trigger = (
    <Button
      variant="ghost"
      className={cn(
        "h-9 gap-2 px-1.5 data-[state=open]:bg-accent sm:pr-2",
        !desktop && panelOpen && "bg-accent",
      )}
      aria-label={`Account menu for ${user.username}`}
      onClick={desktop ? undefined : () => setPanelOpen(true)}
    >
      <UserAvatar
        username={user.username}
        name={user.display_name}
        src={user.avatar_url ?? undefined}
      />
      <span className="hidden max-w-40 truncate font-medium text-sm sm:inline">
        {user.username}
      </span>
      <ChevronDownIcon className="text-muted-foreground" aria-hidden="true" />
    </Button>
  );

  if (!desktop) {
    const go = (to: "/settings" | "/admin", tab?: "about") => {
      setPanelOpen(false);
      navigate(tab ? { to: "/settings", search: { tab } } : { to });
    };
    return (
      <>
        {trigger}
        <Sheet open={panelOpen} onOpenChange={setPanelOpen}>
          <SheetContent
            side="right"
            className="w-[min(20rem,85vw)] gap-0 pb-[max(0.5rem,env(safe-area-inset-bottom))]"
          >
            <SheetHeader className="flex-row items-center gap-3 border-b pr-12">
              <UserAvatar
                username={user.username}
                name={user.display_name}
                src={user.avatar_url ?? undefined}
                className="size-10"
              />
              <div className="flex min-w-0 flex-col">
                <SheetTitle className="truncate text-sm">
                  {user.display_name || user.username}
                </SheetTitle>
                <SheetDescription className="truncate text-xs">@{user.username}</SheetDescription>
              </div>
            </SheetHeader>
            <nav aria-label="Account" className="flex min-h-0 flex-1 flex-col overflow-y-auto p-2">
              <PanelAction icon={<SettingsIcon />} onClick={() => go("/settings")}>
                Settings
              </PanelAction>
              {user.is_admin && (
                <PanelAction icon={<ShieldIcon />} onClick={() => go("/admin")}>
                  Admin
                </PanelAction>
              )}
              <label
                htmlFor={dndId}
                className="flex min-h-11 w-full cursor-pointer items-center gap-3 rounded-md px-3 text-sm hover:bg-accent [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground"
              >
                <BellOffIcon aria-hidden="true" />
                <span className="min-w-0 flex-1 truncate">Do not disturb</span>
                <Switch
                  id={dndId}
                  checked={silent}
                  disabled={!prefs}
                  onCheckedChange={(c) => savePref({ silent_notifications: c })}
                />
              </label>
              <PanelSeparator />
              <p
                id={themeLabelId}
                className="px-3 pt-2 pb-1.5 font-medium text-muted-foreground text-xs"
              >
                Theme
              </p>
              <fieldset
                aria-labelledby={themeLabelId}
                className="mx-1 grid min-w-0 grid-cols-3 gap-1 rounded-lg border-0 bg-muted p-1"
              >
                {themeOptions.map(({ value, label, Icon }) => (
                  <button
                    key={value}
                    type="button"
                    aria-pressed={theme === value}
                    onClick={() => onTheme(value)}
                    className={cn(
                      "flex min-h-11 flex-col items-center justify-center gap-1 rounded-md text-xs outline-none focus-visible:ring-2 focus-visible:ring-ring",
                      theme === value
                        ? "bg-background font-medium text-foreground shadow-sm"
                        : "text-muted-foreground hover:text-foreground",
                    )}
                  >
                    <Icon className="size-4" aria-hidden="true" />
                    {label}
                  </button>
                ))}
              </fieldset>
              <p
                id={paletteLabelId}
                className="px-3 pt-3 pb-1.5 font-medium text-muted-foreground text-xs"
              >
                Colour theme
              </p>
              <fieldset
                aria-labelledby={paletteLabelId}
                className="mx-1 flex min-w-0 flex-wrap gap-1 border-0 p-0"
              >
                {COLOR_THEMES.map((t) => (
                  <button
                    key={t.value}
                    type="button"
                    aria-pressed={palette === t.value}
                    aria-label={t.label}
                    title={t.label}
                    disabled={!prefs}
                    onClick={() => onPalette(t.value)}
                    className="flex size-11 items-center justify-center rounded-md outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50"
                  >
                    <span
                      className={cn(
                        "size-6 rounded-full ring-offset-2 ring-offset-background",
                        palette === t.value && "ring-2 ring-ring",
                      )}
                      style={{ backgroundColor: t.swatch }}
                    />
                  </button>
                ))}
              </fieldset>
              <PanelSeparator />
              <PanelGroupLabel icon={<CircleHelpIcon />}>
                Help & about{version ? ` · ${version}` : ""}
              </PanelGroupLabel>
              <PanelLink icon={<SparklesIcon />} href={releaseUrl(version)}>
                What's new
              </PanelLink>
              <PanelLink icon={<BookOpenIcon />} href={DOCS_URL}>
                Documentation
              </PanelLink>
              <PanelLink icon={<BugIcon />} href={ISSUES_URL}>
                Report an issue
              </PanelLink>
              <PanelAction icon={<InfoIcon />} onClick={() => go("/settings", "about")}>
                About bedocu
              </PanelAction>
              <div className="mt-auto pt-2">
                <PanelSeparator />
                <PanelAction icon={<LogOutIcon />} disabled={logout.isPending} onClick={onLogout}>
                  Log out
                </PanelAction>
              </div>
            </nav>
          </SheetContent>
        </Sheet>
      </>
    );
  }

  return (
    <DropdownMenu open={menuOpen} onOpenChange={setMenuOpen}>
      <DropdownMenuTrigger asChild>{trigger}</DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-64">
        <DropdownMenuLabel className="flex flex-col gap-0.5">
          <span className="truncate">{user.display_name || user.username}</span>
          <span className="truncate font-normal text-muted-foreground text-xs">
            @{user.username}
          </span>
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        <DropdownMenuGroup>
          <DropdownMenuItem asChild>
            <Link to="/settings">
              <SettingsIcon /> Settings
            </Link>
          </DropdownMenuItem>
          {user.is_admin && (
            <DropdownMenuItem asChild>
              <Link to="/admin">
                <ShieldIcon /> Admin
              </Link>
            </DropdownMenuItem>
          )}
          <DropdownMenuItem onSelect={openShortcutsHelp}>
            <KeyboardIcon /> Keyboard shortcuts
            {shortcuts.shortcuts_help && (
              <DropdownMenuShortcut>{formatCombo(shortcuts.shortcuts_help)}</DropdownMenuShortcut>
            )}
          </DropdownMenuItem>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuCheckboxItem
          checked={silent}
          disabled={!prefs}
          onSelect={keepOpen}
          onCheckedChange={(c) => savePref({ silent_notifications: c })}
        >
          Do not disturb
        </DropdownMenuCheckboxItem>
        <DropdownMenuSeparator />
        <DropdownMenuLabel className="font-normal text-muted-foreground text-xs">
          Theme
        </DropdownMenuLabel>
        <DropdownMenuRadioGroup value={theme} onValueChange={onTheme}>
          {themeOptions.map(({ value, label }) => (
            <DropdownMenuRadioItem key={value} value={value} onSelect={keepOpen}>
              {label}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
        <DropdownMenuSub>
          <DropdownMenuSubTrigger disabled={!prefs}>
            <PaletteIcon /> Colour theme
          </DropdownMenuSubTrigger>
          <DropdownMenuSubContent className="w-44">
            <DropdownMenuRadioGroup value={palette ?? ""} onValueChange={onPalette}>
              {COLOR_THEMES.map((t) => (
                <DropdownMenuRadioItem key={t.value} value={t.value} onSelect={keepOpen}>
                  <span
                    aria-hidden="true"
                    className="size-3 shrink-0 rounded-full"
                    style={{ backgroundColor: t.swatch }}
                  />
                  {t.label}
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
          </DropdownMenuSubContent>
        </DropdownMenuSub>
        <DropdownMenuSeparator />
        <DropdownMenuSub>
          <DropdownMenuSubTrigger>
            <CircleHelpIcon /> Help & about
          </DropdownMenuSubTrigger>
          <DropdownMenuSubContent className="w-52">
            <DropdownMenuLabel className="font-normal text-muted-foreground text-xs">
              bedocu {version ?? "…"}
            </DropdownMenuLabel>
            <DropdownMenuItem asChild>
              <a href={releaseUrl(version)} target="_blank" rel="noreferrer noopener">
                <SparklesIcon /> What's new
              </a>
            </DropdownMenuItem>
            <DropdownMenuItem asChild>
              <a href={DOCS_URL} target="_blank" rel="noreferrer noopener">
                <BookOpenIcon /> Documentation
              </a>
            </DropdownMenuItem>
            <DropdownMenuItem asChild>
              <a href={ISSUES_URL} target="_blank" rel="noreferrer noopener">
                <BugIcon /> Report an issue
              </a>
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem asChild>
              <Link to="/settings" search={{ tab: "about" }}>
                <InfoIcon /> About bedocu
              </Link>
            </DropdownMenuItem>
          </DropdownMenuSubContent>
        </DropdownMenuSub>
        <DropdownMenuSeparator />
        <DropdownMenuItem disabled={logout.isPending} onSelect={onLogout}>
          <LogOutIcon /> Log out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
