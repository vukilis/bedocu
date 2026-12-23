// User hover card: hovering, focusing or clicking an "@username" chip inside a
// rendered note shows who that is. The chips are made focusable by Preview
// (mentionCards). Not used on the public share page.
import { lazy, type ReactNode, Suspense } from "react";
import type { UserRef } from "@/lib/api/types";
import { type HoverCardOptions, useHoverCard } from "./use-hover-card";

const loadCard = () => import("./UserCard");
const UserCard = lazy(loadCard);

const OPTIONS: HoverCardOptions = {
  find: (el) => el.closest<HTMLElement>(".markdown-body .mention"),
  load: loadCard,
  openOnClick: true,
};

/**
 * Renders the card for the mention chips inside root; put the returned node
 * anywhere. online = the other users who have the note open (empty when I may
 * not see that).
 */
export function useUserCard(
  root: HTMLElement | null,
  projectId: number | null,
  online?: readonly UserRef[],
): ReactNode {
  const card = useHoverCard(root, OPTIONS);
  if (!card || projectId === null) return null;
  return (
    <Suspense fallback={null}>
      <UserCard
        card={card}
        username={(card.anchor.textContent ?? "").replace(/^@/, "")}
        projectId={projectId}
        online={online}
      />
    </Suspense>
  );
}
