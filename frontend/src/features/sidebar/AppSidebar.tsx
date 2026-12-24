import { useQuery } from "@tanstack/react-query";
import { Link, useRouter, useRouterState } from "@tanstack/react-router";
import {
  ChevronDownIcon,
  FolderPlusIcon,
  HashIcon,
  LayoutTemplateIcon,
  PlusIcon,
} from "lucide-react";
import FoldersIcon from "lucide-react/icons/folders";
import { lazy, type MouseEvent, type ReactNode, Suspense, useEffect, useId, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { BrandLogo } from "@/features/branding/branding";
import { useMyBranding } from "@/features/branding/my-branding";
import { useActiveDocumentId } from "@/features/documents/links";
import { CreateProjectDialog } from "@/features/projects/CreateProjectDialog";
import { onOpenTag, toggleSidebarMode, useSidebarMode } from "@/features/tags/store";
import { NewFromTemplateDialog } from "@/features/templates/lazy";
import { documentQueryOptions, viewOnlyDocument } from "@/lib/api/documents";
import { formatCombo } from "@/lib/shortcuts";
import { useShortcuts } from "@/lib/use-shortcuts";
import { cn } from "@/lib/utils";
import { CalendarSection } from "./CalendarSection";
import { useExpandedProjects } from "./expanded";
import { ProjectTree } from "./ProjectTree";
import { SectionHeading } from "./SectionHeading";
import { SectionNav } from "./SectionNav";
import { sectionAreaOf } from "./sections";
import { SIDEBAR_ID, useSidebar } from "./sidebar-context";
import { useSidebarPrefs } from "./sidebar-prefs";
import { TemplatesSection } from "./TemplatesSection";
import { TypeFilterMenu, useTypeFilter } from "./type-filter";

const TagsPanel = lazy(() => import("./TagsPanel"));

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
  // A "#tag" chip in a note opens the tag's page.
  useEffect(
    () => onOpenTag((tag) => void router.navigate({ to: "/tags", search: { tag } })),
    [router],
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
        <BrandLogo logoUrl={logoUrl} />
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
  const mode = useSidebarMode();
  const show = useSidebarPrefs();
  const projectsHeadingId = useId();
  const tagsCombo = useShortcuts().tags;
  const tagsTitle = `Show tags${tagsCombo ? ` (${formatCombo(tagsCombo)})` : ""}`;

  return (
    <>
      <SidebarHeader>
        <TypeFilterMenu value={typeFilter} onChange={setTypeFilter} />
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label="Show tags"
          aria-pressed={mode === "tags"}
          title={tagsTitle}
          onClick={toggleSidebarMode}
          className={cn(mode === "tags" && "bg-sidebar-accent text-sidebar-accent-foreground")}
        >
          <HashIcon />
        </Button>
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

      <div
        data-density={show.density}
        className="min-h-0 flex-1 overflow-y-auto overscroll-contain"
      >
        {show.calendar && <CalendarSection />}
        {mode === "tags" ? (
          <Suspense
            fallback={<p className="px-4 py-2 text-muted-foreground text-sm">Loading tags…</p>}
          >
            <TagsPanel typeFilter={typeFilter} />
          </Suspense>
        ) : (
          <nav aria-labelledby={projectsHeadingId} className="pt-2">
            <div className="px-2">
              <SectionHeading id={projectsHeadingId} icon={FoldersIcon} title="Projects" />
            </div>
            <ProjectTree
              expanded={expanded}
              onToggle={toggle}
              onPrune={prune}
              onCreateProject={() => setCreateOpen(true)}
              typeFilter={typeFilter}
            />
          </nav>
        )}
        {show.templates && <TemplatesSection />}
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
