import { type DateTimePrefs, formatDateTime } from "@/lib/datetime";

/**
 * "Last modified — date — by user" in a note's footer; on small screens just
 * "date · user" (the full sentence stays in the tooltip). A note whose file
 * was edited outside bedocu since the app last saved it (externalAt) shows
 * "Edited outside bedocu · date" instead: updated_by still names the last
 * user who saved it in the app.
 */
export function LastModified({
  at,
  by,
  prefs,
  externalAt,
}: {
  at: number;
  by?: string;
  prefs?: DateTimePrefs;
  externalAt?: number | null;
}) {
  if (externalAt != null) {
    const when = formatDateTime(externalAt, prefs);
    return (
      <span className="min-w-0 truncate" title={`Edited outside bedocu · ${when}`}>
        <span className="hidden sm:inline">Edited outside bedocu · </span>
        <span className="sm:hidden">Outside edit · </span>
        {when}
      </span>
    );
  }
  const when = formatDateTime(at, prefs);
  const who = by ?? "deleted user";
  return (
    <span className="min-w-0 truncate" title={`Last modified · ${when} · by ${who}`}>
      <span className="hidden sm:inline">Last modified · </span>
      {when}
      <span className="hidden sm:inline"> · by </span>
      <span className="sm:hidden"> · </span>
      {who}
    </span>
  );
}
