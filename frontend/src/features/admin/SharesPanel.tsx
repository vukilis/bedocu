import { Link } from "@tanstack/react-router";
import { CalendarClockIcon, CopyIcon, Link2OffIcon, SearchIcon } from "lucide-react";
import { useId, useMemo, useState } from "react";
import { toast } from "sonner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { DatePicker } from "@/features/calendar/DatePicker";
import { useClientConfig } from "@/lib/api/config";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import {
  useAdminBulkRevokeShares,
  useAdminRevokeShare,
  useAdminShares,
  useAdminUpdateShareExpiry,
} from "@/lib/api/shares";
import type { AdminShare, AdminShareStatus } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";
import {
  dateExpiry,
  EXPIRY_PRESETS,
  filterShares,
  presetExpiry,
  shareFilterOptions,
  toDateInput,
} from "./shares";

const STATUS_LABELS: Record<AdminShareStatus, string> = {
  live: "Live",
  expired: "Expired",
  revoked: "Revoked",
};

function isStatus(v: string): v is AdminShareStatus {
  return v === "live" || v === "expired" || v === "revoked";
}

/** Public read-only links: live, expired and revoked, with bulk revoke and expiry changes. */
export function SharesPanel() {
  const config = useClientConfig();
  const enabled = config.data?.public_sharing ?? false;
  const [status, setStatus] = useState<AdminShareStatus>("live");
  const shares = useAdminShares({ status }, { enabled });
  const revoke = useAdminRevokeShare();
  const bulk = useAdminBulkRevokeShares();
  const prefs = usePreferences().data;
  const [q, setQ] = useState("");
  const [projectId, setProjectId] = useState(0);
  const [creatorId, setCreatorId] = useState(0);
  const [selected, setSelected] = useState<ReadonlySet<number>>(new Set());
  const [confirm, setConfirm] = useState<AdminShare | null>(null);
  const [confirmBulk, setConfirmBulk] = useState(false);
  const [editing, setEditing] = useState<AdminShare | null>(null);
  const id = useId();

  const all = useMemo(() => shares.data ?? [], [shares.data]);
  const options = useMemo(() => shareFilterOptions(all), [all]);
  const visible = useMemo(
    () => filterShares(all, { q, projectId, creatorId }),
    [all, q, projectId, creatorId],
  );
  const live = status === "live";
  const chosen = visible.filter((s) => selected.has(s.id));
  const allChosen = visible.length > 0 && chosen.length === visible.length;

  function switchStatus(v: string) {
    if (!isStatus(v)) return;
    setStatus(v);
    setSelected(new Set());
    setProjectId(0);
    setCreatorId(0);
  }

  function toggle(shareId: number, on: boolean) {
    setSelected((cur) => {
      const next = new Set(cur);
      if (on) next.add(shareId);
      else next.delete(shareId);
      return next;
    });
  }

  async function copy(url: string) {
    try {
      await navigator.clipboard.writeText(url);
      toast.success("Public link copied", { description: url });
    } catch {
      toast.error("Could not access the clipboard.", { description: url });
    }
  }

  function revokeChosen() {
    const list = chosen;
    bulk.mutate(list, {
      onSuccess: (items) => {
        const ok = items.filter((i) => i.ok).length;
        const failed = items.length - ok;
        toast.success(`${ok} ${ok === 1 ? "link" : "links"} revoked`, {
          description: failed > 0 ? `${failed} no longer live.` : undefined,
        });
        setSelected(new Set());
      },
      onError: (err) => toast.error(apiErrorMessage(err, "Could not revoke the links.")),
      onSettled: () => setConfirmBulk(false),
    });
  }

  return (
    <Card>
      <CardContent className="flex flex-col gap-4">
        <div>
          <h2 className="font-semibold">Public links</h2>
          <p className="text-muted-foreground text-sm">
            Read-only links that work without signing in. Archiving a note also ends its link.
          </p>
        </div>
        {config.isSuccess && !enabled ? (
          <p className="py-6 text-center text-muted-foreground text-sm">
            Public sharing is turned off on this server (BEDOCU_PUBLIC_SHARING=false).
          </p>
        ) : (
          <>
            <div className="flex flex-wrap items-center gap-2">
              <Tabs value={status} onValueChange={switchStatus}>
                <TabsList>
                  {(Object.keys(STATUS_LABELS) as AdminShareStatus[]).map((s) => (
                    <TabsTrigger key={s} value={s}>
                      {STATUS_LABELS[s]}
                    </TabsTrigger>
                  ))}
                </TabsList>
              </Tabs>
              <div className="relative min-w-40 flex-1">
                <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
                <Input
                  aria-label="Search public links"
                  placeholder="Search note, project or creator"
                  value={q}
                  onChange={(e) => setQ(e.target.value)}
                  className="pl-8"
                />
              </div>
              <Select value={String(projectId)} onValueChange={(v) => setProjectId(Number(v))}>
                <SelectTrigger id={`${id}-project`} aria-label="Project" className="w-40">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="0">All projects</SelectItem>
                  {options.projects.map((p) => (
                    <SelectItem key={p.id} value={String(p.id)}>
                      {p.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Select value={String(creatorId)} onValueChange={(v) => setCreatorId(Number(v))}>
                <SelectTrigger id={`${id}-creator`} aria-label="Created by" className="w-36">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="0">Anyone</SelectItem>
                  {options.creators.map((c) => (
                    <SelectItem key={c.id} value={String(c.id)}>
                      {c.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            {live && chosen.length > 0 && (
              <div className="flex items-center justify-between gap-2 rounded-md border bg-muted/40 px-3 py-2 text-sm">
                <span>
                  {chosen.length} {chosen.length === 1 ? "link" : "links"} selected
                </span>
                <Button size="sm" variant="destructive" onClick={() => setConfirmBulk(true)}>
                  <Link2OffIcon /> Revoke selected
                </Button>
              </div>
            )}
            {shares.isPending ? (
              <div className="flex flex-col gap-2">
                <Skeleton className="h-10" />
                <Skeleton className="h-10" />
              </div>
            ) : shares.isError ? (
              <p className="text-destructive text-sm" role="alert">
                {apiErrorMessage(shares.error, "Could not load the public links.")}
              </p>
            ) : visible.length === 0 ? (
              <p className="py-6 text-center text-muted-foreground text-sm">
                {all.length === 0
                  ? `No ${STATUS_LABELS[status].toLowerCase()} public links.`
                  : "No link matches the filters."}
              </p>
            ) : (
              <div className="rounded-lg border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      {live && (
                        <TableHead className="w-0">
                          <Checkbox
                            aria-label="Select every link shown"
                            checked={allChosen ? true : chosen.length > 0 ? "indeterminate" : false}
                            onCheckedChange={(c) =>
                              setSelected(
                                c === true ? new Set(visible.map((s) => s.id)) : new Set(),
                              )
                            }
                          />
                        </TableHead>
                      )}
                      <TableHead>Note</TableHead>
                      <TableHead className="hidden md:table-cell">Created</TableHead>
                      <TableHead className="hidden sm:table-cell">
                        {status === "revoked"
                          ? "Revoked"
                          : status === "expired"
                            ? "Expired"
                            : "Expires"}
                      </TableHead>
                      {live && (
                        <TableHead className="w-0">
                          <span className="sr-only">Actions</span>
                        </TableHead>
                      )}
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {visible.map((s) => {
                      const when = status === "revoked" ? s.revoked_at : s.expires_at;
                      const whenText = when === null ? "Never" : formatDateTime(when, prefs);
                      return (
                        <TableRow
                          key={s.id}
                          data-state={selected.has(s.id) ? "selected" : undefined}
                        >
                          {live && (
                            <TableCell>
                              <Checkbox
                                aria-label={`Select the link of ${s.document_title || "Untitled"}`}
                                checked={selected.has(s.id)}
                                onCheckedChange={(c) => toggle(s.id, c === true)}
                              />
                            </TableCell>
                          )}
                          <TableCell className="whitespace-normal">
                            <div className="flex min-w-0 flex-col">
                              <Link
                                to="/d/$docId"
                                params={{ docId: String(s.document_id) }}
                                className="break-words font-medium underline-offset-4 hover:underline"
                              >
                                {s.document_title || "Untitled"}
                              </Link>
                              <span className="break-words text-muted-foreground text-xs">
                                {s.project_name}
                                <span className="sm:hidden">
                                  {" · "}
                                  {live
                                    ? s.expires_at === null
                                      ? "never expires"
                                      : `expires ${whenText}`
                                    : `${STATUS_LABELS[status].toLowerCase()} ${whenText}`}
                                </span>
                              </span>
                            </div>
                          </TableCell>
                          <TableCell className="hidden md:table-cell">
                            <div className="flex flex-col">
                              <span>{formatDateTime(s.created_at, prefs)}</span>
                              <span className="text-muted-foreground text-xs">
                                by {s.created_by?.username ?? "deleted user"}
                              </span>
                            </div>
                          </TableCell>
                          <TableCell className="hidden sm:table-cell">{whenText}</TableCell>
                          {live && (
                            <TableCell>
                              <div className="flex justify-end gap-1">
                                <Button
                                  variant="ghost"
                                  size="icon-sm"
                                  aria-label={`Copy the public link of ${s.document_title}`}
                                  title="Copy link"
                                  onClick={() => void copy(s.url)}
                                >
                                  <CopyIcon />
                                </Button>
                                <Button
                                  variant="ghost"
                                  size="icon-sm"
                                  aria-label={`Change when the link of ${s.document_title} expires`}
                                  title="Change expiry"
                                  onClick={() => setEditing(s)}
                                >
                                  <CalendarClockIcon />
                                </Button>
                                <Button
                                  variant="ghost"
                                  size="icon-sm"
                                  aria-label={`Revoke the public link of ${s.document_title}`}
                                  title="Revoke"
                                  onClick={() => setConfirm(s)}
                                >
                                  <Link2OffIcon />
                                </Button>
                              </div>
                            </TableCell>
                          )}
                        </TableRow>
                      );
                    })}
                  </TableBody>
                </Table>
              </div>
            )}
          </>
        )}
        <AlertDialog open={confirm !== null} onOpenChange={(o) => !o && setConfirm(null)}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>Revoke the public link?</AlertDialogTitle>
              <AlertDialogDescription>
                “{confirm?.document_title}” will no longer be readable through its link. A new link
                can be created later; the old one never works again.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Cancel</AlertDialogCancel>
              <AlertDialogAction
                onClick={() => {
                  if (!confirm) return;
                  revoke.mutate(confirm, {
                    onSuccess: () => toast.success("Public link revoked"),
                    onError: (err) =>
                      toast.error(apiErrorMessage(err, "Could not revoke the link.")),
                  });
                }}
              >
                Revoke
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
        <AlertDialog open={confirmBulk} onOpenChange={setConfirmBulk}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>
                Revoke {chosen.length} public {chosen.length === 1 ? "link" : "links"}?
              </AlertDialogTitle>
              <AlertDialogDescription>
                The notes will no longer be readable through these links. New links can be created
                later; the old ones never work again.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Cancel</AlertDialogCancel>
              <AlertDialogAction
                variant="destructive"
                disabled={bulk.isPending}
                onClick={(ev) => {
                  ev.preventDefault();
                  revokeChosen();
                }}
              >
                Revoke
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
        <Dialog open={editing !== null} onOpenChange={(o) => !o && setEditing(null)}>
          <DialogContent className="sm:max-w-sm">
            {editing && <ExpiryForm share={editing} onDone={() => setEditing(null)} />}
          </DialogContent>
        </Dialog>
      </CardContent>
    </Card>
  );
}

function ExpiryForm({ share, onDone }: { share: AdminShare; onDone: () => void }) {
  const id = useId();
  const update = useAdminUpdateShareExpiry();
  const prefs = usePreferences().data;
  const [date, setDate] = useState(share.expires_at === null ? "" : toDateInput(share.expires_at));
  const [error, setError] = useState("");

  function save(expiresAt: number | null) {
    setError("");
    update.mutate(
      { share, expiresAt },
      {
        onSuccess: () => {
          toast.success(
            expiresAt === null
              ? "The link never expires"
              : `The link expires ${formatDateTime(expiresAt, prefs)}`,
          );
          onDone();
        },
        onError: (err) => setError(apiErrorMessage(err, "Could not change the expiry.")),
      },
    );
  }

  return (
    <div className="flex flex-col gap-4">
      <DialogHeader>
        <DialogTitle>Change expiry</DialogTitle>
        <DialogDescription>
          “{share.document_title || "Untitled"}”{" "}
          {share.expires_at === null
            ? "never expires now."
            : `expires ${formatDateTime(share.expires_at, prefs)}.`}
        </DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-1.5">
        <span className="font-medium text-sm">From now</span>
        <div className="flex flex-wrap gap-2">
          {EXPIRY_PRESETS.map((p) => (
            <Button
              key={p.days}
              type="button"
              variant="outline"
              size="sm"
              disabled={update.isPending}
              onClick={() => save(presetExpiry(p.days))}
            >
              {p.label}
            </Button>
          ))}
        </div>
      </div>
      <form
        className="flex flex-col gap-1.5"
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          const v = dateExpiry(date);
          if (typeof v === "string") setError(v);
          else save(v);
        }}
      >
        <Label htmlFor={`${id}-date`}>Or on a date (end of the day)</Label>
        <div className="flex gap-2">
          <DatePicker
            id={`${id}-date`}
            value={date}
            min={toDateInput(Date.now())}
            onChange={setDate}
            className="min-w-0 flex-1"
            aria-invalid={error !== "" || undefined}
          />
          <Button type="submit" disabled={update.isPending}>
            Save
          </Button>
        </div>
      </form>
      {error && (
        <p className="text-destructive text-sm" role="alert">
          {error}
        </p>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          Cancel
        </Button>
      </DialogFooter>
    </div>
  );
}
