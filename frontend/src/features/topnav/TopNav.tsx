import { Link } from "@tanstack/react-router";
import { MenuIcon, PanelLeftIcon } from "lucide-react";
import { Logo } from "@/components/logo";
import { Button } from "@/components/ui/button";
import { SearchButton } from "@/features/search/SearchButton";
import { SIDEBAR_ID, useSidebar } from "@/features/sidebar/sidebar-context";
import type { User } from "@/lib/api/types";
import { NotificationBell } from "./NotificationBell";
import { ShortcutsHelpHost } from "./shortcuts-help";
import { useTopNavSlotRef } from "./slot";
import { UserMenu } from "./UserMenu";

const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.userAgent);

/** Bar above the page: sidebar toggle, page title slot, search (Ctrl/Cmd+K), notifications, user menu. */
export function TopNav({ user }: { user: User }) {
  const { isDesktop, open, toggle } = useSidebar();
  const slotRef = useTopNavSlotRef();
  const label = isDesktop ? (open ? "Hide sidebar" : "Show sidebar") : "Open navigation";

  return (
    <header
      data-topnav
      className="flex h-12 shrink-0 items-center gap-2 border-b bg-background px-2 md:px-3"
    >
      <Button
        variant="ghost"
        size="icon-sm"
        onClick={toggle}
        aria-label={label}
        aria-expanded={open}
        aria-controls={SIDEBAR_ID}
        title={`${label} (${isMac ? "⌘" : "Ctrl+"}B)`}
      >
        {isDesktop ? <PanelLeftIcon /> : <MenuIcon />}
      </Button>
      {!open && (
        <Link
          to="/"
          aria-label="bedocu home"
          className="rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <Logo className="size-5" />
        </Link>
      )}
      {/* Page title slot (see TopNavSlot). */}
      <div ref={slotRef} className="flex min-w-0 flex-1 items-center gap-2" />
      <SearchButton />
      <NotificationBell />
      <UserMenu user={user} />
      <ShortcutsHelpHost />
    </header>
  );
}
