import { useQuery } from "@tanstack/react-query";
import { Link, useRouter } from "@tanstack/react-router";
import { FolderPlusIcon, PlusIcon } from "lucide-react";
import { type MouseEvent, useEffect, useState } from "react";
import { Logo } from "@/components/logo";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { CreateCategoryDialog } from "@/features/categories/CreateCategoryDialog";
import { useActiveDocumentId } from "@/features/documents/links";
import { documentQueryOptions, viewOnlyDocument } from "@/lib/api/documents";
import { CategoryTree } from "./CategoryTree";
import { useExpandedCategories } from "./expanded";
import { SIDEBAR_ID, useSidebar } from "./sidebar-context";

/**
 * Left sidebar. At/above `md` it is an inline column that collapses to
 * nothing (Ctrl/Cmd+B or the top-nav button); below `md` it is an overlay
 * sheet opened from the top-nav hamburger and closed by navigating.
 */
export function AppSidebar() {
  const { isDesktop, collapsed, mobileOpen, setMobileOpen } = useSidebar();
  const router = useRouter();

  useEffect(
    () => router.subscribe("onBeforeNavigate", () => setMobileOpen(false)),
    [router, setMobileOpen],
  );

  if (isDesktop) {
    return (
      <aside
        id={SIDEBAR_ID}
        aria-label="Sidebar"
        data-collapsed={collapsed}
        inert={collapsed}
        className="h-svh w-64 shrink-0 overflow-hidden border-r bg-sidebar text-sidebar-foreground transition-[width] duration-200 ease-out data-[collapsed=true]:w-0 data-[collapsed=true]:border-r-0 motion-reduce:transition-none"
      >
        <div className="flex h-full w-64 flex-col">
          <SidebarBody />
        </div>
      </aside>
    );
  }

  // Also close on a click on a link to the page we're already on (no navigation event).
  const closeOnLink = (e: MouseEvent) => {
    if (e.target instanceof Element && e.target.closest("a[href]")) setMobileOpen(false);
  };

  return (
    <Sheet open={mobileOpen} onOpenChange={setMobileOpen}>
      <SheetContent
        id={SIDEBAR_ID}
        side="left"
        showCloseButton={false}
        aria-describedby={undefined}
        onClickCapture={closeOnLink}
        className="w-72 max-w-[85vw] gap-0 bg-sidebar p-0 text-sidebar-foreground"
      >
        <SheetTitle className="sr-only">Navigation</SheetTitle>
        <SidebarBody />
      </SheetContent>
    </Sheet>
  );
}

function SidebarBody() {
  const [createOpen, setCreateOpen] = useState(false);
  const { expanded, toggle, expand, prune } = useExpandedCategories();
  useExpandActiveCategory(expand);

  return (
    <>
      <div className="flex h-12 shrink-0 items-center gap-2 border-b pr-2 pl-3">
        <Link
          to="/"
          className="flex min-w-0 flex-1 items-center gap-2 rounded-md font-semibold tracking-tight outline-none focus-visible:ring-2 focus-visible:ring-sidebar-ring"
        >
          <Logo />
          <span className="truncate">BeDocu</span>
        </Link>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label="New category"
          title="New category"
          onClick={() => setCreateOpen(true)}
        >
          <FolderPlusIcon />
        </Button>
      </div>

      <nav aria-label="Categories" className="min-h-0 flex-1 overflow-y-auto overscroll-contain">
        <CategoryTree
          expanded={expanded}
          onToggle={toggle}
          onPrune={prune}
          onCreateCategory={() => setCreateOpen(true)}
        />
      </nav>

      <div className="shrink-0 border-t p-2">
        <Button asChild className="w-full">
          <Link to="/new">
            <PlusIcon /> New Note
          </Link>
        </Button>
      </div>

      <CreateCategoryDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={(c) => expand(c.id)}
      />
    </>
  );
}

/**
 * Expands the category of the document being viewed, so a deep link shows
 * where the document lives. Reads the document page's own query without
 * fetching (enabled: false still receives cache updates).
 */
function useExpandActiveCategory(expand: (id: number) => void) {
  const id = useActiveDocumentId();
  const doc = useQuery({ ...documentQueryOptions(id ?? 0), enabled: false });
  // A view-only note has no data, but its 403 body carries the category.
  const categoryId =
    id !== undefined
      ? (doc.data?.category_id ?? viewOnlyDocument(doc.error)?.category_id)
      : undefined;
  useEffect(() => {
    if (categoryId) expand(categoryId);
  }, [categoryId, expand]);
}
