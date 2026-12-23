// Link hover preview: hovering or focusing a note link (/docs/... or /d/<id>)
// inside a rendered note shows a card with the target's title, path and first
// lines. Not used on the public share page.
import { lazy, type ReactNode, Suspense } from "react";
import { NOTE_LINK } from "./link-target";
import { type HoverCardOptions, useHoverCard } from "./use-hover-card";

const loadCard = () => import("./LinkPreviewCard");
const LinkPreviewCard = lazy(loadCard);

const OPTIONS: HoverCardOptions = {
  find: (el) => {
    const a = el.closest<HTMLAnchorElement>("a[href]");
    return a && !a.target && NOTE_LINK.test(a.getAttribute("href") ?? "") ? a : null;
  },
  load: loadCard,
};

/** Renders the hover card for note links inside root; put the returned node anywhere. */
export function useLinkPreview(root: HTMLElement | null): ReactNode {
  const card = useHoverCard(root, OPTIONS);
  if (!card) return null;
  return (
    <Suspense fallback={null}>
      <LinkPreviewCard card={card} href={card.anchor.getAttribute("href") ?? ""} />
    </Suspense>
  );
}
