import { describe, expect, it } from "vitest";
import { queryKeys } from "./api/keys";
import type { LiveEvent } from "./api/types";
import { liveInvalidations } from "./live";

const ev = (type: string, e: Partial<LiveEvent> = {}): LiveEvent => ({
  seq: 1,
  time: 0,
  type,
  ...e,
});

describe("liveInvalidations", () => {
  it("refreshes a saved note and the lists that show it", () => {
    const inv = liveInvalidations(ev("document.updated", { project_id: 2, document_id: 7 }));
    expect(inv.docs).toEqual([7]);
    expect(inv.keys).toContainEqual(queryKeys.projectDocuments(2));
    expect(inv.keys).toContainEqual(queryKeys.versions(7));
    expect(inv.keys).toContainEqual(queryKeys.calendarAll);
  });

  it("leaves the sidebar row alone on a content-only save", () => {
    const inv = liveInvalidations(
      ev("document.updated", { project_id: 2, document_id: 7, fields: ["content"] }),
    );
    expect(inv.keys).not.toContainEqual(queryKeys.projectDocuments(2));
  });

  it("refreshes both projects of a move", () => {
    const inv = liveInvalidations(
      ev("document.moved", { project_id: 2, prev_project_id: 3, document_id: 7 }),
    );
    expect(inv.keys).toContainEqual(queryKeys.projectDocuments(2));
    expect(inv.keys).toContainEqual(queryKeys.projectDocuments(3));
  });

  it("maps the other areas", () => {
    expect(liveInvalidations(ev("folder.renamed", { project_id: 1 })).docs).toBe("all");
    expect(liveInvalidations(ev("access.changed")).keys).toContainEqual(queryKeys.projects);
    expect(liveInvalidations(ev("lock.acquired", { document_id: 4 })).keys).toContainEqual(
      queryKeys.documentLock(4),
    );
    expect(liveInvalidations(ev("notification.created")).keys).toEqual([
      queryKeys.notificationsAll,
    ]);
    expect(liveInvalidations(ev("presentation.started", { document_id: 4 })).keys).toContainEqual(
      queryKeys.presentation(4),
    );
    expect(liveInvalidations(ev("presentation.slide", { document_id: 4 })).keys).toEqual([]);
    expect(liveInvalidations(ev("unknown.thing"))).toEqual({ keys: [], docs: [] });
  });
});
