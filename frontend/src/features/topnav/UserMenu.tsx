import { Link, useNavigate } from "@tanstack/react-router";
import {
  ArchiveIcon,
  ChevronDownIcon,
  InfoIcon,
  LogOutIcon,
  PaperclipIcon,
  SettingsIcon,
  ShieldIcon,
} from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { isTheme } from "@/features/theme/theme";
import { useThemePreference } from "@/features/theme/theme-provider";
import { useLogout } from "@/lib/api/auth";
import type { User } from "@/lib/api/types";
import { UserAvatar } from "./UserAvatar";

// No icons here: the radio indicator takes the icon column, so the labels
// line up with the items above.
const themeOptions = [
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
  { value: "system", label: "System" },
] as const;

const onThemeError = () => toast.error("Could not save the theme.");

/** Avatar + username + chevron; opens Settings, Archive, Attachments, About, theme, Logout. */
export function UserMenu({ user }: { user: User }) {
  const navigate = useNavigate();
  const logout = useLogout();
  const { theme, setTheme } = useThemePreference({ onError: onThemeError });

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          className="h-9 gap-2 px-1.5 data-[state=open]:bg-accent sm:pr-2"
          aria-label={`Account menu for ${user.username}`}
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
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-56">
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
          <DropdownMenuItem asChild>
            <Link to="/archive">
              <ArchiveIcon /> Archive
            </Link>
          </DropdownMenuItem>
          <DropdownMenuItem asChild>
            <Link to="/attachments">
              <PaperclipIcon /> Attachments
            </Link>
          </DropdownMenuItem>
          <DropdownMenuItem asChild>
            <Link to="/about">
              <InfoIcon /> About
            </Link>
          </DropdownMenuItem>
          {user.is_admin && (
            <DropdownMenuItem asChild>
              <Link to="/admin">
                <ShieldIcon /> Admin
              </Link>
            </DropdownMenuItem>
          )}
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuLabel className="font-normal text-muted-foreground text-xs">
          Theme
        </DropdownMenuLabel>
        <DropdownMenuRadioGroup
          value={theme}
          onValueChange={(v) => {
            if (isTheme(v) && v !== theme) setTheme(v);
          }}
        >
          {themeOptions.map(({ value, label }) => (
            <DropdownMenuRadioItem
              key={value}
              value={value}
              // Keep the menu open so the change can be seen and undone.
              onSelect={(e) => e.preventDefault()}
            >
              {label}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          disabled={logout.isPending}
          onSelect={() =>
            logout.mutate(undefined, {
              onSettled: () => navigate({ to: "/login", search: {}, replace: true }),
            })
          }
        >
          <LogOutIcon /> Log out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
