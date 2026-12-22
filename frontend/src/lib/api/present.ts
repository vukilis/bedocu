// Live presentations of a note (v8.0.0, internal/present on the server):
// one presenter per note, followers get the slide over the event stream.
import { useQuery } from "@tanstack/react-query";
import { useLiveConnected } from "../live";
import { api, isApiError } from "./client";
import { queryKeys } from "./keys";
import type { Presentation, PresentationResponse } from "./types";

/** Header that carries the presenter's or follower's token on leave (Go: httpapi.PresentationTokenHeader). */
export const PRESENTATION_TOKEN_HEADER = "X-Presentation-Token";

/** How often presenter and followers renew their lease (presenter TTL 2 min, follower 75 s). */
export const PRESENT_HEARTBEAT_MS = 30_000;

/** A follower's poll of the slide while the event stream is down. */
export const FOLLOW_POLL_MS = 2_000;

/** GET /documents/{id}/presentation: the note's live presentation, if any (read access). */
export function getPresentation(docId: number, signal?: AbortSignal) {
  return api.get<PresentationResponse>(`documents/${docId}/presentation`, { signal });
}

/**
 * The note's live presentation (read view banner): refreshed by
 * presentation.started/ended events, polled while the stream is down.
 */
export function usePresentation(docId: number, enabled = true) {
  const live = useLiveConnected();
  return useQuery({
    queryKey: queryKeys.presentation(docId),
    queryFn: ({ signal }) => getPresentation(docId, signal),
    select: (r) => r.presentation,
    enabled,
    refetchInterval: live ? false : PRESENT_HEARTBEAT_MS,
  });
}

/**
 * PUT /documents/{id}/presentation: start, renew or move the slide of my
 * presentation; force takes over my own session from another tab. Throws
 * 409 presentation_active while someone else presents.
 */
export function putPresentation(
  docId: number,
  body: { token: string; slide: number; slides: number; force?: boolean },
) {
  return api.put<PresentationResponse>(`documents/${docId}/presentation`, body);
}

/** DELETE /documents/{id}/presentation: ends my presentation (keepalive: outlives the page). */
export function endPresentation(docId: number, token: string) {
  return api.delete<void>(`documents/${docId}/presentation`, {
    headers: { [PRESENTATION_TOKEN_HEADER]: token },
    keepalive: true,
  });
}

/** PUT /documents/{id}/presentation/viewers: follow (and renew); null = it ended. */
export function followPresentation(docId: number, token: string) {
  return api.put<PresentationResponse>(`documents/${docId}/presentation/viewers`, { token });
}

/** DELETE /documents/{id}/presentation/viewers: stop following (keepalive). */
export function unfollowPresentation(docId: number, token: string) {
  return api.delete<void>(`documents/${docId}/presentation/viewers`, {
    headers: { [PRESENTATION_TOKEN_HEADER]: token },
    keepalive: true,
  });
}

/** The live presentation from a 409 presentation_active error, else null. */
export function activePresentation(error: unknown): Presentation | null {
  if (!isApiError(error) || error.code !== "presentation_active") return null;
  const body = error.body;
  if (typeof body === "object" && body !== null && "presentation" in body) {
    return body.presentation as Presentation;
  }
  return null;
}
