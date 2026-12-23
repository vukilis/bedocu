// The user hover card (lazy chunk, see use-user-card.tsx). Everything comes
// from the project's member list, which the note loaded for its chips.
import { UserAvatar } from "@/features/topnav/UserAvatar";
import { useMe } from "@/lib/api/auth";
import { useProjectMembers } from "@/lib/api/refs";
import type { UserRef } from "@/lib/api/types";
import { HoverCardPopover } from "./HoverCardPopover";
import type { HoverCard } from "./use-hover-card";

export default function UserCard({
  card,
  username,
  projectId,
  online,
}: {
  card: HoverCard;
  username: string;
  projectId: number;
  online?: readonly UserRef[];
}) {
  const members = useProjectMembers(projectId).data;
  const me = useMe().data;
  const user = members?.find((m) => m.username.toLowerCase() === username.toLowerCase());
  if (!user) return null;
  const name = user.display_name || user.username;
  return (
    <HoverCardPopover card={card} className="w-auto min-w-52 max-w-72">
      <div className="flex items-center gap-3">
        <UserAvatar
          username={user.username}
          name={name}
          src={user.avatar_url ?? undefined}
          className="size-12 [&_[data-slot=avatar-fallback]]:text-base"
        />
        <div className="flex min-w-0 flex-col">
          <p className="flex min-w-0 items-center gap-2">
            <span className="truncate font-medium" title={name}>
              {name}
            </span>
            {user.id === me?.id && (
              <span className="shrink-0 rounded-full bg-muted px-1.5 text-muted-foreground text-xs">
                You
              </span>
            )}
          </p>
          <p className="truncate text-muted-foreground text-xs">@{user.username}</p>
          {online?.some((u) => u.id === user.id) && (
            <p className="mt-1 flex items-center gap-1.5 text-emerald-600 text-xs dark:text-emerald-400">
              <span className="size-2 rounded-full bg-emerald-500" aria-hidden="true" />
              Viewing this note now
            </p>
          )}
        </div>
      </div>
    </HoverCardPopover>
  );
}
