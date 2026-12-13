import { useQuery } from "@tanstack/react-query";
import { Link, useRouter, useRouterState } from "@tanstack/react-router";
import { ChevronDownIcon, FolderPlusIcon, LayoutTemplateIcon, PlusIcon } from "lucide-react";
import { type MouseEvent, type ReactNode, useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { WorkspaceLogo } from "@/features/branding/branding";
import { useMyBranding } from "@/features/branding/my-branding";
import { useActiveDocumentId } from "@/features/documents/links";
import { CreateProjectDialog } from "@/features/projects/CreateProjectDialog";
import { NewFromTemplateDialog } from "@/features/templates/lazy";
import { documentQueryOptions, viewOnlyDocument } from "@/lib/api/documents";
import { useExpandedProjects } from "./expanded";
import { ProjectTree } from "./ProjectTree";
import { SectionNav } from "./SectionNav";
import { sectionAreaOf } from "./sections";
import { SIDEBAR_ID, useSidebar } from "./sidebar-context";
import { TemplatesSection } from "./TemplatesSection";
import { TypeFilterMenu, useTypeFilter } from "./type-filter";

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
  const area = useRouterState({ select: (s) => sectionAreaOf(s.location.pathname) });
  if (area) {
    return (
      <>
        <SidebarHeader />
        <SectionNav area={area} />
      </>
    );
  }
  return <NotesSidebarBody />;
}

function SidebarHeader({ children }: { children?: ReactNode }) {
  const { name, logoUrl } = useMyBranding();
  return (
    <div className="flex h-12 shrink-0 items-center gap-2 border-b pr-2 pl-3">
      <Link
        to="/"
        className="flex min-w-0 flex-1 items-center gap-2 rounded-md font-semibold tracking-tight outline-none focus-visible:ring-2 focus-visible:ring-sidebar-ring"
      >
        <WorkspaceLogo logoUrl={logoUrl} />
        <span className="truncate">{name}</span>
      </Link>
      {children}
    </div>
  );
}

/** The project tree, templates and the New Note button. */
function NotesSidebarBody() {
  const [createOpen, setCreateOpen] = useState(false);
  const [fromTemplate, setFromTemplate] = useState(false);
  const { expanded, toggle, expand, prune } = useExpandedProjects();
  useExpandActiveProject(expand);
  const [typeFilter, setTypeFilter] = useTypeFilter();

  return (
    <>
      <SidebarHeader>
        <TypeFilterMenu value={typeFilter} onChange={setTypeFilter} />
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label="New project"
          title="New project"
          onClick={() => setCreateOpen(true)}
        >
          <FolderPlusIcon />
        </Button>
      </SidebarHeader>

      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain">
        <nav aria-label="Projects">
          <ProjectTree
            expanded={expanded}
            onToggle={toggle}
            onPrune={prune}
            onCreateProject={() => setCreateOpen(true)}
            typeFilter={typeFilter}
          />
        </nav>
        <TemplatesSection />
      </div>

      <div className="flex shrink-0 gap-px border-t p-2">
        <Button asChild className="min-w-0 flex-1 rounded-r-none">
          <Link to="/new">
            <PlusIcon /> New Note
          </Link>
        </Button>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button className="rounded-l-none px-2" aria-label="More ways to create a note">
              <ChevronDownIcon />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" side="top">
            <DropdownMenuItem onSelect={() => setFromTemplate(true)}>
              <LayoutTemplateIcon /> New from template…
            </DropdownMenuItem>
            <DropdownMenuItem asChild>
              <Link to="/templates/new">
                <PlusIcon /> New template
              </Link>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <NewFromTemplateDialog open={fromTemplate} onOpenChange={setFromTemplate} />

      <CreateProjectDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={(c) => expand(c.id)}
      />
    </>
  );
}

/**
 * Expands the project of the document being viewed, so a deep link shows
 * where the document lives. Reads the document page's own query without
 * fetching (enabled: false still receives cache updates).
 */
function useExpandActiveProject(expand: (id: number) => void) {
  const id = useActiveDocumentId();
  const doc = useQuery({ ...documentQueryOptions(id ?? 0), enabled: false });
  // A view-only note has no data, but its 403 body carries the project.
  const projectId =
    id !== undefined
      ? (doc.data?.project_id ?? viewOnlyDocument(doc.error)?.project_id)
      : undefined;
  useEffect(() => {
    if (projectId) expand(projectId);
  }, [projectId, expand]);
}
