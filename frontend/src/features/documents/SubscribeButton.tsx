import { BellIcon, BellRingIcon } from "lucide-react";
import { toast } from "sonner";
import { apiErrorMessage } from "@/lib/api/errors";
import { useSetSubscription, useSubscription } from "@/lib/api/refs";
import { IconButton } from "./DocumentActions";

/**
 * Follow the note: when someone else changes its content or title, a
 * notification arrives in the bell. Pressed while I follow it.
 */
export function SubscribeButton({ docId }: { docId: number }) {
  const sub = useSubscription(docId);
  const set = useSetSubscription(docId);
  const on = sub.data?.subscribed ?? false;
  const label = on ? "Unfollow: stop notifying me of changes" : "Follow: notify me of changes";
  return (
    <IconButton
      label={label}
      pressed={on}
      disabled={sub.isPending || set.isPending}
      onClick={() =>
        set.mutate(!on, {
          onSuccess: (r) =>
            toast.success(r.subscribed ? "You will be notified of changes" : "Unfollowed"),
          onError: (err) => toast.error(apiErrorMessage(err, "Could not change the subscription.")),
        })
      }
    >
      {on ? <BellRingIcon /> : <BellIcon />}
    </IconButton>
  );
}
