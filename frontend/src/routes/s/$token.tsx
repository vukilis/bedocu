import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { lazy, Suspense, useMemo } from "react";
import { Logo } from "@/components/logo";
import { Skeleton } from "@/components/ui/skeleton";
import { useDocumentTitle } from "@/features/branding/branding";
import { loadPreview } from "@/features/editor/preload";
import { DEFAULT_BRAND_NAME } from "@/features/theme/appearance";
import { PublicThemeSync, useTheme } from "@/features/theme/theme-provider";
import { isApiError } from "@/lib/api/client";
import { usePublicPresence } from "@/lib/api/insights";
import { publicAttachmentBase, publicShareQueryOptions } from "@/lib/api/shares";
import { formatDateTime } from "@/lib/datetime";

/**
 * /s/<token>: a note shared through a public read-only link. No login, no app
 * shell (sidebar, top nav), no Monaco: only the preview chunk (markdown-it,
 * DOMPurify, shiki on demand). The server answers 404 for /s/* when public
 * sharing is off.
 */
export const Route = createFileRoute("/s/$token")({
  loader: ({ context, params }) => {
    void loadPreview();
    void context.queryClient.prefetchQuery(publicShareQueryOptions(params.token));
  },
  component: PublicSharePage,
});

const Preview = lazy(loadPreview);

function ContentSkeleton() {
  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-3 px-6 py-4">
      <Skeleton className="h-6 w-1/2" />
      <Skeleton className="h-4 w-full" />
      <Skeleton className="h-4 w-5/6" />
      <Skeleton className="h-4 w-2/3" />
    </div>
  );
}

function PublicSharePage() {
  const { token } = Route.useParams();
  const doc = useQuery(publicShareQueryOptions(token));
  // Counted as a guest of the note while the page shows it (no identity sent).
  usePublicPresence(token, doc.isSuccess);
  const { resolvedTheme } = useTheme();

  const emojiData = doc.data?.emojis;
  const emojis = useMemo(() => new Map(Object.entries(emojiData ?? {})), [emojiData]);

  // Always on a click here: the visitor made no choice about other sites.
  const embedIds = doc.data?.embeds;
  const embeds = useMemo(() => ({ enabled: embedIds ?? [], autoload: false }), [embedIds]);

  const title = doc.data?.title;
  useDocumentTitle(title || undefined);

  return (
    <div className="flex h-svh flex-col bg-background">
      <PublicThemeSync />
      <header className="flex h-12 shrink-0 items-center gap-2 border-b px-3 md:px-4">
        <Logo className="size-5" />
        <span className="max-w-[40%] shrink-0 truncate text-muted-foreground text-sm">
          {DEFAULT_BRAND_NAME}
        </span>
        <span aria-hidden="true" className="text-muted-foreground text-sm">
          /
        </span>
        <h1 className="min-w-0 flex-1 truncate font-semibold text-sm">{title ?? ""}</h1>
        <span className="text-muted-foreground text-xs">Read-only</span>
      </header>
      <main className="flex min-h-0 flex-1 flex-col">
        {doc.isPending ? (
          <ContentSkeleton />
        ) : doc.isError ? (
          <div className="flex flex-1 flex-col items-center justify-center gap-2 p-6 text-center">
            <p role="alert" className="font-semibold">
              {isApiError(doc.error) && doc.error.code === "too_many_requests"
                ? "Too many requests"
                : "This link is not available"}
            </p>
            <p className="max-w-sm text-muted-foreground text-sm">
              {isApiError(doc.error) && doc.error.code === "too_many_requests"
                ? "Please wait a minute and reload the page."
                : "It may have expired or been revoked, or the note is no longer shared."}
            </p>
          </div>
        ) : (
          <>
            <Suspense fallback={<ContentSkeleton />}>
              <Preview
                className="min-h-0 flex-1"
                source={doc.data.content}
                projectId={null}
                dir={doc.data.dir}
                docType={doc.data.type}
                emojis={emojis}
                embeds={embeds}
                attachmentBase={publicAttachmentBase(token)}
                syntaxTheme={resolvedTheme === "dark" ? "github-dark" : "github-light"}
                fontSize={16}
                delay={0}
              />
            </Suspense>
            <footer className="border-t px-3 py-2 text-muted-foreground text-xs md:px-4">
              Last modified · {formatDateTime(doc.data.updated_at)}
              {doc.data.expires_at !== null && (
                <> · Link expires · {formatDateTime(doc.data.expires_at)}</>
              )}
            </footer>
          </>
        )}
      </main>
    </div>
  );
}
