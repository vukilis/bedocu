import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { cn } from "@/lib/utils";
import { avatarColor, initials } from "./avatar";

/** User avatar: the uploaded image if any, else colored initials (also while the image loads). */
export function UserAvatar({
  username,
  name,
  src,
  className,
}: {
  username: string;
  /** Display name used for the initials; defaults to username. */
  name?: string;
  src?: string;
  className?: string;
}) {
  return (
    <Avatar className={cn("size-7", className)}>
      {src && <AvatarImage src={src} alt="" />}
      <AvatarFallback
        className={cn("font-medium text-[0.7rem] text-white", avatarColor(username))}
        aria-hidden="true"
      >
        {initials(name || username)}
      </AvatarFallback>
    </Avatar>
  );
}
