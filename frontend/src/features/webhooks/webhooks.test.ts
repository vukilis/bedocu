import { describe, expect, it } from "vitest";
import type { Webhook } from "@/lib/api/types";
import {
  deliveryResult,
  deliveryState,
  eventGroups,
  eventLabel,
  eventSummary,
  formOf,
  groupState,
  nextAttempt,
  patchOf,
  projectIdOf,
  togglePicked,
  urlProblem,
  webhookState,
} from "./webhooks";

const OFFERED = [
  "document.created",
  "document.updated",
  "project.created",
  "access.changed",
  "future.thing",
];

const hook = (over: Partial<Webhook> = {}): Webhook => ({
  id: 1,
  name: "CI",
  url: "https://hooks.example.com/in",
  event_types: ["document.created"],
  project_limited: false,
  project_id: null,
  project_name: "",
  enabled: true,
  disabled_reason: "",
  problem: "",
  failure_count: 0,
  pending: 0,
  retrying: 0,
  created_by: "alice",
  created_at: 0,
  updated_at: 0,
  ...over,
});

describe("events", () => {
  it("groups the offered types by area and keeps unknown ones", () => {
    expect(eventGroups(OFFERED)).toEqual([
      { label: "Notes", types: ["document.created", "document.updated"] },
      { label: "Projects", types: ["project.created"] },
      { label: "Access", types: ["access.changed"] },
      { label: "Other", types: ["future.thing"] },
    ]);
    expect(eventLabel("document.created")).toBe("Note created");
    expect(eventLabel("future.thing")).toBe("future.thing");
  });

  it("toggles a group", () => {
    const notes = ["document.created", "document.updated"];
    const some = new Set(["document.created"]);
    expect(groupState(notes, some)).toBe("indeterminate");
    expect(groupState(notes, togglePicked(some, notes, true))).toBe(true);
    expect(groupState(notes, togglePicked(some, notes, false))).toBe(false);
    expect(some.size).toBe(1);
  });

  it("summarizes the picked types", () => {
    expect(eventSummary(OFFERED, OFFERED)).toBe("All events");
    expect(eventSummary(["document.created"], OFFERED)).toBe("Note created");
    expect(eventSummary(["document.created", "document.updated"], OFFERED)).toBe(
      "Note created, Note edited",
    );
    expect(eventSummary(OFFERED.slice(0, 4), OFFERED)).toBe("Note created and 3 more");
  });
});

describe("webhookState", () => {
  it("names the most important thing first", () => {
    expect(webhookState(hook(), false)).toEqual({ label: "On", tone: "ok" });
    expect(webhookState(hook({ enabled: false }), false).label).toBe("Off");
    const failures = webhookState(hook({ enabled: false, disabled_reason: "failures" }), false);
    expect(failures.label).toBe("Switched off");
    expect(failures.detail).toContain("in a row failed");
    expect(webhookState(hook({ enabled: false, disabled_reason: "gone" }), false).detail).toContain(
      "410",
    );
    expect(webhookState(hook({ problem: "project", failure_count: 3 }), false).label).toBe(
      "Not sending",
    );
    expect(webhookState(hook({ problem: "secret" }), true).detail).toContain("BEDOCU_SECRET_KEY");
    expect(webhookState(hook({ problem: "secret" }), false).detail).not.toContain("BEDOCU");
    expect(webhookState(hook({ failure_count: 1, retrying: 2 }), false)).toEqual({
      label: "Failing",
      tone: "warning",
      detail: "1 delivery in a row failed for good. 2 deliveries are waiting for another try.",
    });
  });
});

describe("form", () => {
  it("sends only what changed", () => {
    const w = hook({ project_limited: true, project_id: null });
    const form = formOf(w);
    expect(form.project).toBe("gone");
    expect(patchOf(w, form, OFFERED)).toEqual({});
    expect(patchOf(w, { ...form, name: " CI ", project: "all" }, OFFERED)).toEqual({
      project_id: null,
    });
    expect(
      patchOf(
        w,
        {
          ...form,
          name: "New",
          project: "7",
          types: new Set(["project.created", "document.created"]),
        },
        OFFERED,
      ),
    ).toEqual({ name: "New", project_id: 7, event_types: ["document.created", "project.created"] });
    expect(formOf(null)).toEqual({ name: "", url: "", types: new Set(), project: "all" });
    expect(formOf(hook({ project_limited: true, project_id: 4 })).project).toBe("4");
    expect(projectIdOf("all")).toBeNull();
  });

  it("hints at addresses that can't work", () => {
    expect(urlProblem("", false)).toBe("");
    expect(urlProblem("https://example.com/x", false)).toBe("");
    expect(urlProblem("http://example.com/x", false)).toContain("https://");
    expect(urlProblem("http://10.0.0.1/x", true)).toBe("");
    expect(urlProblem("example.com", false)).toContain("full address");
    expect(urlProblem("ftp://example.com", true)).toContain("full address");
  });
});

describe("deliveries", () => {
  it("describes the state, result and next try", () => {
    expect(deliveryState({ status: "ok", attempts: 1 }).label).toBe("Delivered");
    expect(deliveryState({ status: "failed", attempts: 8 }).label).toBe("Failed");
    expect(deliveryState({ status: "pending", attempts: 0 }).label).toBe("Waiting");
    expect(deliveryState({ status: "pending", attempts: 2 }).label).toBe("Will retry");
    expect(deliveryResult({ status_code: 204, error: "" })).toBe("HTTP 204");
    expect(deliveryResult({ status_code: null, error: "connection refused" })).toBe(
      "connection refused",
    );
    expect(deliveryResult({ status_code: 500, error: "receiver answered with an error" })).toBe(
      "HTTP 500: receiver answered with an error",
    );
    expect(nextAttempt(1000, 2000)).toBe("next try now");
    expect(nextAttempt(40_000, 0)).toBe("next try within a minute");
    expect(nextAttempt(8 * 60_000, 0)).toBe("next try in 8 minutes");
  });
});
