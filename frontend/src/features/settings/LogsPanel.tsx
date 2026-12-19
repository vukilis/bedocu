import { useMemo, useState } from "react";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { useLogs } from "@/lib/api/account";
import {
  EMPTY_LOG_FILTER,
  isLogFiltered,
  type LogFilterState,
  logRangeInvalid,
  toLogFilter,
} from "./log-filter";
import { LogFilterBar, LogTable } from "./log-view";

/** Settings → Logs: the user's own activity. Everyone's is in Admin → Logs (v6.0.0). */
export function LogsPanel() {
  const [state, setState] = useState<LogFilterState>(EMPTY_LOG_FILTER);
  const filter = useMemo(() => toLogFilter(state), [state]);
  const badRange = logRangeInvalid(state);
  const logs = useLogs("me", filter, { enabled: !badRange });

  return (
    <Card>
      <CardHeader>
        <CardTitle>Activity log</CardTitle>
        <CardDescription>
          What you did in bedocu, newest first: sign-ins, edits and settings changes.
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <LogFilterBar value={state} onChange={setState} />
        <LogTable
          logs={logs}
          showUser={false}
          filtered={isLogFiltered(state)}
          badRange={badRange}
        />
      </CardContent>
    </Card>
  );
}
