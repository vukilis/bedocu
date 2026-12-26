import { describe, expect, it } from "vitest";
import type { LogEntry } from "@/lib/api/types";
import { formatBytes, logActions, logDetails, logLabel } from "./log-labels";

const entry = (
  category: LogEntry["category"],
  action: string,
  meta: Record<string, unknown> = {},
) => ({
  category,
  action,
  meta,
});

describe("log labels", () => {
  it("names known and unknown actions", () => {
    expect(logLabel(entry("auth", "login"))).toBe("Signed in");
    expect(logLabel(entry("admin", "binding_set"))).toBe("Granted a role access to a project");
    expect(logLabel(entry("document", "share_create"))).toBe("Created a public link");
    expect(logLabel(entry("project", "folder_rename"))).toBe("Renamed a folder");
    expect(logLabel(entry("project", "collection_create"))).toBe("Created a collection");
    expect(logLabel(entry("project", "collection_move"))).toBe(
      "Moved a collection to another project",
    );
    expect(logLabel(entry("document", "future_thing"))).toBe("Future thing");
  });

  it.each([
    [
      entry("project", "create", { name: "Docs", via: "oauth", via_key: "Notes app" }),
      "“Docs” · with app “Notes app”",
    ],
    [
      entry("auth", "oauth_failed", { reason: "code_reused", app: "Notes app" }),
      "code reused · app “Notes app”",
    ],
    [
      entry("admin", "oauth_app_update", {
        name: "New",
        old_name: "Old",
        changed: ["redirect_uris"],
        enabled: false,
      }),
      "“Old” → “New” · redirect uris · turned off",
    ],
    [entry("document", "update", { title: "Plan", version: 3 }), "“Plan”"],
    [
      entry("document", "update", { title: "B", old_title: "A", autosave: true }),
      "“A” → “B” · autosave",
    ],
    [entry("document", "update", { title: "B", from_folder: "", folder: "x" }), "“B” · moved"],
    [entry("project", "rename", { old_name: "Old", name: "New" }), "“Old” → “New”"],
    [
      entry("project", "folder_rename", {
        name: "Docs",
        old_folder: "api/v2",
        folder: "api/v3",
        documents: 2,
      }),
      "“Docs” · “api/v2” → “api/v3” · 2 documents",
    ],
    [
      entry("project", "folder_move", {
        project: "Docs",
        collection: "Guide",
        folder: "api/v2",
        to_project: "Ops",
        to_collection: "Runbooks",
        new_folder: "v2",
        moved: 3,
      }),
      "“Docs / Guide / api/v2” → “Ops / Runbooks / v2” · 3 documents",
    ],
    [
      entry("settings", "username_change", {
        old_username: "ana",
        new_username: "ana2",
        fields: ["username"],
      }),
      "“ana” → “ana2”",
    ],
    [
      entry("settings", "preferences_update", { changed: ["theme", "note_text_size"] }),
      "theme, note text size",
    ],
    [
      entry("auth", "login_failed", { username: "bob", reason: "invalid_credentials" }),
      "@bob · invalid credentials",
    ],
    [entry("session", "revoke_others", { count: 1 }), "1 session"],
    [
      entry("document", "backup_download", { documents: 3, attachments: 1, projects: 2 }),
      "3 documents · 1 attachment",
    ],
    [
      entry("document", "backup_import", {
        conflict: "skip",
        projects_created: 1,
        documents_created: 3,
        documents_updated: 0,
        attachments_created: 1,
        failed: 2,
      }),
      "3 documents created · 1 attachment · 2 failed",
    ],
    [
      entry("admin", "binding_set", { project_id: 4, can_read: true, can_write: false }),
      "read only",
    ],
    [
      entry("admin", "binding_set", {
        project_id: 4,
        can_view: true,
        can_read: false,
        can_write: false,
      }),
      "view only",
    ],
    [
      entry("admin", "user_delete", { username: "x", projects_transferred: 2 }),
      "@x · 2 projects transferred",
    ],
    [entry("attachment", "upload", { name: "a.png", size_bytes: 2048 }), "“a.png” · 2.0 KB"],
    [
      entry("project", "folder_rename", {
        name: "Docs",
        collection_id: 3,
        collection: "Guide",
        old_folder: "api",
        folder: "ref",
        documents: 1,
      }),
      "“Docs / Guide” · “api” → “ref” · 1 document",
    ],
    [
      entry("project", "collection_create", { name: "Guide", project_id: 2, project: "Docs" }),
      "“Guide” · in “Docs”",
    ],
    [
      entry("project", "collection_rename", {
        old_name: "Guide",
        name: "Handbook",
        project_id: 2,
        project_name: "Docs",
      }),
      "“Guide” → “Handbook” · in “Docs”",
    ],
    [
      entry("project", "collection_move", {
        name: "Guide",
        from_project_id: 2,
        from_project: "Docs",
        project_id: 5,
        project: "Wiki",
      }),
      "“Guide” · “Docs” → “Wiki”",
    ],
    [entry("project", "collection_delete", { name: "Old", project_id: 2 }), "“Old”"],
    [
      entry("document", "update", {
        title: "B",
        from_project_id: 1,
        from_collection_id: null,
        from_folder: "",
        project_id: 1,
        collection_id: 4,
        folder: "",
      }),
      "“B” · moved",
    ],
    [
      entry("document", "create", { title: "A", project_id: 1, collection_id: 4, folder: "x" }),
      "“A”",
    ],
    [
      entry("document", "backup_import", {
        collections_created: 2,
        documents_created: 3,
        documents_updated: 0,
      }),
      "3 documents created · 2 collections created",
    ],
    [
      entry("project", "permission_set", {
        role: "editors",
        old_access: "view",
        access: "write",
        project: "Docs",
      }),
      "role “editors” · view → write · in “Docs”",
    ],
    [
      entry("project", "permission_set", {
        subject: "user",
        username: "ana",
        access: "manage",
        project: "Docs",
        collection: "API",
      }),
      "user @ana · manage · in “Docs / API”",
    ],
    [
      entry("project", "permission_delete", { subject: "group", group: "ops", old_access: "read" }),
      "group “ops” · was read",
    ],
    [entry("admin", "group_member_add", { name: "ops", username: "ana" }), "“ops” · @ana"],
    [
      entry("settings", "webhook_update", {
        name: "Chat bot",
        host: "new.example.com",
        old_host: "old.example.com",
        changed: "url, event_types",
      }),
      "“Chat bot” · old.example.com → new.example.com · changed url, event types",
    ],
    [
      entry("settings", "webhook_update", {
        name: "Chat bot",
        host: "hooks.example.com",
        changed: "enabled",
        enabled: true,
      }),
      "“Chat bot” · hooks.example.com · switched on",
    ],
    [
      entry("settings", "webhook_test", {
        name: "Chat bot",
        host: "hooks.example.com",
        ok: false,
        status_code: 500,
      }),
      "“Chat bot” · hooks.example.com · failed · HTTP 500",
    ],
    [
      entry("admin", "webhook_auto_disable", {
        name: "CI",
        host: "ci.example.com",
        reason: "gone",
      }),
      "“CI” · ci.example.com · the receiver answered 410 Gone",
    ],
    [entry("auth", "logout"), ""],
  ])("describes %o", (e, want) => {
    expect(logDetails(e)).toBe(want);
  });

  it("formats bytes", () => {
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(1536)).toBe("1.5 KB");
    expect(formatBytes(25 * 1024 * 1024)).toBe("25 MB");
  });
});

describe("log actions", () => {
  it("lists one area's known actions", () => {
    const auth = logActions("auth");
    expect(auth.length).toBeGreaterThan(0);
    expect(auth.every((a) => a.category === "auth" && a.value === `auth/${a.action}`)).toBe(true);
    expect(auth.map((a) => a.value)).toContain("auth/login");
  });

  it("orders every area by area, then label", () => {
    const all = logActions();
    expect(all[0]?.category).toBe("auth");
    expect(all.map((a) => a.value)).toContain("admin/logs_export");
  });

  it("describes a log export", () => {
    expect(
      logDetails(
        entry("admin", "logs_export", { rows: 12, category: "auth", action: "login", from: 1 }),
      ),
    ).toBe("12 rows · auth, login · date range");
  });
});
