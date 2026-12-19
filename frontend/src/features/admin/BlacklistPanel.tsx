import { Link } from "@tanstack/react-router";
import {
  CheckIcon,
  DownloadIcon,
  FlaskConicalIcon,
  PencilIcon,
  PlusIcon,
  Trash2Icon,
  UploadIcon,
} from "lucide-react";
import { type FormEvent, useId, useRef, useState } from "react";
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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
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
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import {
  BLACKLIST_EXPORT_URL,
  useBlacklistFlags,
  useBlacklistRules,
  useCreateBlacklistRule,
  useDeleteBlacklistRule,
  useImportBlacklist,
  useResolveBlacklistFlag,
  useTestBlacklistPattern,
  useUpdateBlacklistRule,
} from "@/lib/api/blacklist";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import type { BlacklistAction, BlacklistKind, BlacklistRule } from "@/lib/api/types";
import { formatDateTime, formatRelative } from "@/lib/datetime";
import { locationLabel } from "@/lib/location-label";
import {
  ACTION_LABELS,
  BLACKLIST_KINDS,
  defaultAction,
  groupRules,
  hitLabel,
  KIND_INFO,
  parseBlacklistExport,
  patternProblem,
} from "./blacklist";

/** Admin → Blacklist: sign-up and content rules, and the notes flagged by content rules. */
export function BlacklistPanel() {
  return (
    <section className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Blacklist</CardTitle>
          <CardDescription>
            Block sign-ups by email, username or IP, and reject or flag notes that contain certain
            text. Regular expressions use Go syntax (RE2) and ignore case.
          </CardDescription>
        </CardHeader>
      </Card>
      <RulesCard />
      <FlagsCard />
    </section>
  );
}

function RulesCard() {
  const rules = useBlacklistRules();
  const [editing, setEditing] = useState<BlacklistRule | BlacklistKind | null>(null);
  const [deleting, setDeleting] = useState<BlacklistRule | null>(null);
  const del = useDeleteBlacklistRule();

  return (
    <Card className="gap-4 py-4">
      <CardHeader className="sm:px-4">
        <CardTitle>Rules</CardTitle>
        <CardDescription>
          Sign-up rules apply only to new self-service accounts; content rules apply to everyone,
          admins included.
        </CardDescription>
        <CardAction className="flex flex-wrap justify-end gap-2">
          <Button size="sm" variant="outline" asChild>
            <a href={BLACKLIST_EXPORT_URL} download="bedocu-blacklist.json">
              <DownloadIcon /> Export
            </a>
          </Button>
          <ImportButton />
          <Button size="sm" onClick={() => setEditing("email")}>
            <PlusIcon /> Add rule
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="flex flex-col gap-5 sm:px-4">
        {rules.isPending ? (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-10" />
            <Skeleton className="h-10" />
          </div>
        ) : rules.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(rules.error, "Could not load the rules.")}
          </p>
        ) : (
          groupRules(rules.data).map(([kind, items]) => (
            <div key={kind} className="flex flex-col gap-2">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <h3 className="font-medium text-sm">{KIND_INFO[kind].label}</h3>
                  <p className="text-muted-foreground text-xs">{KIND_INFO[kind].help}</p>
                </div>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={`Add ${KIND_INFO[kind].label} rule`}
                  title="Add rule"
                  onClick={() => setEditing(kind)}
                >
                  <PlusIcon />
                </Button>
              </div>
              {items.length === 0 ? (
                <p className="text-muted-foreground text-sm">No rules.</p>
              ) : (
                <ul className="flex flex-col divide-y rounded-md border">
                  {items.map((r) => (
                    <RuleRow
                      key={r.id}
                      rule={r}
                      onEdit={() => setEditing(r)}
                      onDelete={() => setDeleting(r)}
                    />
                  ))}
                </ul>
              )}
            </div>
          ))
        )}
      </CardContent>

      <Dialog open={editing !== null} onOpenChange={(o) => !o && setEditing(null)}>
        <DialogContent className="sm:max-w-md">
          {editing !== null && (
            <RuleForm
              rule={typeof editing === "string" ? null : editing}
              initialKind={typeof editing === "string" ? editing : editing.kind}
              onDone={() => setEditing(null)}
            />
          )}
        </DialogContent>
      </Dialog>

      <AlertDialog open={deleting !== null} onOpenChange={(o) => !o && setDeleting(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete this rule?</AlertDialogTitle>
            <AlertDialogDescription>
              <code className="break-all">{deleting?.pattern}</code> will no longer be checked.
              Flags it raised stay in the list.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={del.isPending}
              onClick={(ev) => {
                ev.preventDefault();
                const r = deleting;
                if (!r) return;
                del.mutate(r.id, {
                  onSuccess: () => toast.success("Rule deleted"),
                  onError: (err) => toast.error(apiErrorMessage(err, "Could not delete the rule.")),
                  onSettled: () => setDeleting(null),
                });
              }}
            >
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  );
}

function RuleRow({
  rule,
  onEdit,
  onDelete,
}: {
  rule: BlacklistRule;
  onEdit: () => void;
  onDelete: () => void;
}) {
  const prefs = usePreferences().data;
  return (
    <li className="flex items-center gap-2 px-3 py-2">
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          <code className="break-all text-sm">{rule.pattern}</code>
          {rule.is_regex && <Badge variant="secondary">regex</Badge>}
          {rule.kind === "content" && (
            <Badge variant={rule.action === "reject" ? "destructive" : "outline"}>
              {ACTION_LABELS[rule.action]}
            </Badge>
          )}
        </div>
        {rule.note && (
          <span className="break-words text-muted-foreground text-xs">{rule.note}</span>
        )}
      </div>
      <span
        className="shrink-0 text-right text-muted-foreground text-xs tabular-nums"
        title={
          rule.last_hit_at !== null
            ? `Last hit ${formatDateTime(rule.last_hit_at, prefs)}`
            : undefined
        }
      >
        {hitLabel(rule.hit_count)}
        {rule.last_hit_at !== null && (
          <span className="block">last {formatRelative(rule.last_hit_at)}</span>
        )}
      </span>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={`Edit ${rule.pattern}`}
        title="Edit"
        onClick={onEdit}
      >
        <PencilIcon />
      </Button>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={`Delete ${rule.pattern}`}
        title="Delete"
        onClick={onDelete}
      >
        <Trash2Icon />
      </Button>
    </li>
  );
}

function isKind(v: string): v is BlacklistKind {
  return (BLACKLIST_KINDS as readonly string[]).includes(v);
}

function RuleForm({
  rule,
  initialKind,
  onDone,
}: {
  rule: BlacklistRule | null;
  initialKind: BlacklistKind;
  onDone: () => void;
}) {
  const id = useId();
  const create = useCreateBlacklistRule();
  const update = useUpdateBlacklistRule();
  const [kind, setKind] = useState<BlacklistKind>(initialKind);
  const [pattern, setPattern] = useState(rule?.pattern ?? "");
  const [isRegex, setIsRegex] = useState(rule?.is_regex ?? false);
  const [action, setAction] = useState<BlacklistAction>(rule?.action ?? defaultAction(kind));
  const [note, setNote] = useState(rule?.note ?? "");
  const [error, setError] = useState("");
  const pending = create.isPending || update.isPending;

  function submit(e: FormEvent) {
    e.preventDefault();
    const problem = patternProblem(kind, pattern, isRegex);
    if (problem) {
      setError(problem);
      return;
    }
    setError("");
    const body = {
      pattern: pattern.trim(),
      is_regex: isRegex,
      action: kind === "content" ? action : "block",
      note: note.trim(),
    } as const;
    const opts = {
      onSuccess: () => {
        toast.success(rule ? "Rule saved" : "Rule added");
        onDone();
      },
      onError: (err: unknown) => setError(apiErrorMessage(err, "Could not save the rule.")),
    };
    if (rule) update.mutate({ id: rule.id, ...body }, opts);
    else create.mutate({ kind, ...body }, opts);
  }

  return (
    <form onSubmit={submit} className="flex flex-col gap-4" noValidate>
      <DialogHeader>
        <DialogTitle>{rule ? "Edit rule" : "Add rule"}</DialogTitle>
        <DialogDescription>{KIND_INFO[kind].help}</DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-kind`}>Kind</Label>
        <Select
          value={kind}
          disabled={rule !== null}
          onValueChange={(v) => {
            if (!isKind(v)) return;
            setKind(v);
            setAction(defaultAction(v));
          }}
        >
          <SelectTrigger id={`${id}-kind`} className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {BLACKLIST_KINDS.map((k) => (
              <SelectItem key={k} value={k}>
                {KIND_INFO[k].label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-pattern`}>Pattern</Label>
        <Input
          id={`${id}-pattern`}
          value={pattern}
          onChange={(e) => setPattern(e.target.value)}
          placeholder={isRegex ? "^spam[0-9]+$" : KIND_INFO[kind].placeholder}
          autoComplete="off"
          spellCheck={false}
          className="font-mono"
          aria-invalid={error !== "" || undefined}
        />
      </div>
      <div className="flex items-center gap-3">
        <Switch id={`${id}-regex`} checked={isRegex} onCheckedChange={setIsRegex} />
        <Label htmlFor={`${id}-regex`}>Regular expression (Go RE2, ignores case)</Label>
      </div>
      {kind === "content" && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-action`}>Action</Label>
          <Select value={action} onValueChange={(v) => setAction(v === "flag" ? "flag" : "reject")}>
            <SelectTrigger id={`${id}-action`} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="reject">Reject: the note is not saved</SelectItem>
              <SelectItem value="flag">Flag: save and notify admins</SelectItem>
            </SelectContent>
          </Select>
        </div>
      )}
      <PatternTester kind={kind} pattern={pattern} isRegex={isRegex} />
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-note`}>Note (optional)</Label>
        <Textarea
          id={`${id}-note`}
          value={note}
          onChange={(e) => setNote(e.target.value)}
          placeholder="Why this rule exists"
          rows={2}
        />
      </div>
      {error && (
        <p className="text-destructive text-sm" role="alert">
          {error}
        </p>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          Cancel
        </Button>
        <Button type="submit" disabled={pending}>
          {pending ? "Saving…" : rule ? "Save" : "Add"}
        </Button>
      </DialogFooter>
    </form>
  );
}

const SAMPLE_PLACEHOLDER: Record<BlacklistKind, string> = {
  email: "someone@example.com",
  username: "newuser",
  ip: "203.0.113.7",
  content: "Text of a note",
};

/** Tries the pattern being edited against a sample, without saving it. */
function PatternTester({
  kind,
  pattern,
  isRegex,
}: {
  kind: BlacklistKind;
  pattern: string;
  isRegex: boolean;
}) {
  const id = useId();
  const test = useTestBlacklistPattern();
  const [input, setInput] = useState("");
  const result = test.data;
  const stale =
    test.variables !== undefined &&
    (test.variables.kind !== kind ||
      test.variables.pattern !== pattern ||
      test.variables.is_regex !== isRegex ||
      test.variables.input !== input);

  function run() {
    if (pattern.trim() === "" || input.trim() === "") return;
    test.mutate({ kind, pattern, is_regex: isRegex, input });
  }

  return (
    <div className="flex flex-col gap-1.5 rounded-md border bg-muted/30 p-3">
      <Label htmlFor={`${id}-sample`}>Test the pattern</Label>
      <div className="flex gap-2">
        <Input
          id={`${id}-sample`}
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              run();
            }
          }}
          placeholder={SAMPLE_PLACEHOLDER[kind]}
          autoComplete="off"
          spellCheck={false}
        />
        <Button
          type="button"
          variant="outline"
          disabled={test.isPending || pattern.trim() === "" || input.trim() === ""}
          onClick={run}
        >
          <FlaskConicalIcon /> Test
        </Button>
      </div>
      {test.isError ? (
        <p className="text-destructive text-xs" role="alert">
          {apiErrorMessage(test.error, "Could not test the pattern.")}
        </p>
      ) : result && !stale ? (
        <p
          className={`text-xs ${result.match ? "text-emerald-700 dark:text-emerald-400" : "text-muted-foreground"}`}
          role="status"
        >
          {result.match ? (
            <>
              Matches: <code className="break-all">{result.text}</code>
            </>
          ) : (
            "No match."
          )}
        </p>
      ) : (
        <p className="text-muted-foreground text-xs">Nothing is saved by a test.</p>
      )}
    </div>
  );
}

/** Imports a blacklist export (JSON); existing rules are skipped. */
function ImportButton() {
  const input = useRef<HTMLInputElement>(null);
  const imp = useImportBlacklist();

  async function onFile(file: File) {
    const parsed = parseBlacklistExport(await file.text());
    if (typeof parsed === "string") {
      toast.error(parsed);
      return;
    }
    imp.mutate(parsed, {
      onSuccess: (r) => {
        const parts = [`${r.skipped} already existed`];
        if (r.issues.length > 0) parts.push(`${r.issues.length} invalid`);
        const first = r.issues
          .slice(0, 3)
          .map((i) => `#${i.index + 1} ${i.pattern}: ${i.error}`)
          .join("; ");
        toast.success(`${r.created} ${r.created === 1 ? "rule" : "rules"} imported`, {
          description: [parts.join(", "), first].filter(Boolean).join(". "),
        });
      },
      onError: (err) => toast.error(apiErrorMessage(err, "Could not import the rules.")),
    });
  }

  return (
    <>
      <input
        ref={input}
        type="file"
        accept="application/json,.json"
        className="hidden"
        onChange={(e) => {
          const f = e.target.files?.[0];
          e.target.value = "";
          if (f) void onFile(f);
        }}
      />
      <Button
        size="sm"
        variant="outline"
        disabled={imp.isPending}
        onClick={() => input.current?.click()}
      >
        <UploadIcon /> {imp.isPending ? "Importing…" : "Import"}
      </Button>
    </>
  );
}

function FlagsCard() {
  const [status, setStatus] = useState<"open" | "resolved">("open");
  const flags = useBlacklistFlags(status);
  const resolve = useResolveBlacklistFlag();
  const prefs = usePreferences().data;
  const items = flags.data?.pages.flatMap((p) => p.items) ?? [];

  return (
    <Card className="gap-4 py-4">
      <CardHeader className="sm:px-4">
        <CardTitle>Flagged notes</CardTitle>
        <CardDescription>
          Notes saved with text a flag rule matched. Admins are notified; resolve a flag once it has
          been checked.
        </CardDescription>
        <CardAction>
          <Tabs value={status} onValueChange={(v) => setStatus(v === "resolved" ? v : "open")}>
            <TabsList>
              <TabsTrigger value="open">Open</TabsTrigger>
              <TabsTrigger value="resolved">Resolved</TabsTrigger>
            </TabsList>
          </Tabs>
        </CardAction>
      </CardHeader>
      <CardContent className="flex flex-col gap-3 sm:px-4">
        {flags.isPending ? (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-12" />
            <Skeleton className="h-12" />
          </div>
        ) : flags.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(flags.error, "Could not load the flagged notes.")}
          </p>
        ) : items.length === 0 ? (
          <p className="py-4 text-center text-muted-foreground text-sm">
            {status === "open" ? "No open flags." : "No resolved flags."}
          </p>
        ) : (
          <ul className="flex flex-col divide-y rounded-md border">
            {items.map((f) => (
              <li key={f.id} className="flex items-start gap-3 px-3 py-2">
                <div className="flex min-w-0 flex-1 flex-col gap-0.5 text-sm">
                  <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                    <Link
                      to="/d/$docId"
                      params={{ docId: String(f.document.id) }}
                      className="break-words font-medium underline-offset-4 hover:underline"
                    >
                      {f.document.title || "Untitled"}
                    </Link>
                    {f.document.archived && <Badge variant="secondary">archived</Badge>}
                  </div>
                  <span className="break-words text-muted-foreground text-xs">
                    {locationLabel({
                      projectName: f.document.project_name,
                      folder: f.document.dir,
                    })}
                  </span>
                  <span className="break-words">
                    Matched <code className="break-all">{f.match}</code>
                    {f.rule ? (
                      <span className="text-muted-foreground">
                        {" "}
                        by {f.rule.is_regex ? "regex" : "rule"}{" "}
                        <code className="break-all">{f.rule.pattern}</code>
                      </span>
                    ) : (
                      <span className="text-muted-foreground"> (rule deleted)</span>
                    )}
                  </span>
                  <span className="text-muted-foreground text-xs">
                    Saved by {f.user?.username ?? "a deleted user"} ·{" "}
                    {formatDateTime(f.created_at, prefs)}
                    {f.resolved_at !== null && (
                      <>
                        {" "}
                        · resolved by {f.resolved_by?.username ?? "a deleted user"} ·{" "}
                        {formatDateTime(f.resolved_at, prefs)}
                      </>
                    )}
                  </span>
                </div>
                {f.resolved_at === null && (
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={resolve.isPending && resolve.variables === f.id}
                    onClick={() =>
                      resolve.mutate(f.id, {
                        onSuccess: () => toast.success("Flag resolved"),
                        onError: (err) =>
                          toast.error(apiErrorMessage(err, "Could not resolve the flag.")),
                      })
                    }
                  >
                    <CheckIcon /> Resolve
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
        {flags.hasNextPage && (
          <Button
            variant="outline"
            size="sm"
            className="self-center"
            disabled={flags.isFetchingNextPage}
            onClick={() => void flags.fetchNextPage()}
          >
            {flags.isFetchingNextPage ? "Loading…" : "Load more"}
          </Button>
        )}
      </CardContent>
    </Card>
  );
}
