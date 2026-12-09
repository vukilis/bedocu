import { type DateTimePrefs, formatDateTime } from "@/lib/datetime";

/**
 * "Last modified — date — by user" in a note's footer; on small screens just
 * "date · user" (the full sentence stays in the tooltip).
 */
export function LastModified({
  at,
  by,
  prefs,
}: {
  at: number;
  by?: string;
  prefs?: DateTimePrefs;
}) {
  const when = formatDateTime(at, prefs);
  const who = by ?? "deleted user";
  return (
    <span className="min-w-0 truncate" title={`Last modified — ${when} — by ${who}`}>
      <span className="hidden sm:inline">Last modified — </span>
      {when}
      <span className="hidden sm:inline"> — by </span>
      <span className="sm:hidden"> · </span>
      {who}
    </span>
  );
}
