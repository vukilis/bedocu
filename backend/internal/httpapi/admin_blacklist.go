package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/blacklist"
	"github.com/vukilis/bedocu/internal/notes"
)

// Blacklists (v5.1.0, decided 2026-12-18): admins edit the sign-up and
// content rules and work through the flagged notes (Admin → Blacklist).

// BlacklistRuleResponse is one rule. Timestamps are unix ms.
type BlacklistRuleResponse struct {
	ID        int64    `json:"id"`
	Kind      string   `json:"kind"` // email | username | ip | content
	Pattern   string   `json:"pattern"`
	IsRegex   bool     `json:"is_regex"`
	Action    string   `json:"action"` // block | reject | flag
	Note      string   `json:"note"`
	CreatedBy *UserRef `json:"created_by"`
	CreatedAt int64    `json:"created_at"`
	UpdatedAt int64    `json:"updated_at"`
	// HitCount: how often the rule blocked, rejected or flagged (written
	// in batches, so up to a second late); LastHitAt null = never.
	HitCount  int64  `json:"hit_count"`
	LastHitAt *int64 `json:"last_hit_at"`
}

// BlacklistRuleRequest creates a rule (POST) or changes one (PATCH: absent
// field = keep; kind can't change).
type BlacklistRuleRequest struct {
	Kind    string  `json:"kind"`
	Pattern *string `json:"pattern"`
	IsRegex *bool   `json:"is_regex"`
	Action  *string `json:"action"`
	Note    *string `json:"note"`
}

// BlacklistFlagDocument is the flagged note.
type BlacklistFlagDocument struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	ProjectID   int64  `json:"project_id"`
	ProjectName string `json:"project_name"`
	Dir         string `json:"dir"`
	Archived    bool   `json:"archived"`
}

// BlacklistFlagRule is the rule a flag came from (null once deleted).
type BlacklistFlagRule struct {
	ID      int64  `json:"id"`
	Pattern string `json:"pattern"`
	IsRegex bool   `json:"is_regex"`
}

// BlacklistFlagResponse is one flag. Timestamps are unix ms.
type BlacklistFlagResponse struct {
	ID         int64                 `json:"id"`
	Document   BlacklistFlagDocument `json:"document"`
	Rule       *BlacklistFlagRule    `json:"rule"`
	User       *UserRef              `json:"user"`
	Match      string                `json:"match"`
	CreatedAt  int64                 `json:"created_at"`
	ResolvedAt *int64                `json:"resolved_at"`
	ResolvedBy *UserRef              `json:"resolved_by"`
}

// BlacklistFlagPage is one page of flags.
type BlacklistFlagPage struct {
	Items      []BlacklistFlagResponse `json:"items"`
	NextCursor *string                 `json:"next_cursor"`
}

func registerAdminBlacklistRoutes(api *routeTable, d Deps) {
	api.handle("GET /api/v1/admin/blacklist/rules", ResAdmin, Admin, handleListBlacklistRules(d))
	api.handle("POST /api/v1/admin/blacklist/rules", ResAdmin, Admin, handleCreateBlacklistRule(d))
	api.handle("PATCH /api/v1/admin/blacklist/rules/{id}", ResAdmin, Admin, handleUpdateBlacklistRule(d))
	api.handle("DELETE /api/v1/admin/blacklist/rules/{id}", ResAdmin, Admin, handleDeleteBlacklistRule(d))
	api.handle("GET /api/v1/admin/blacklist/flags", ResAdmin, Admin, handleListBlacklistFlags(d))
	api.handle("POST /api/v1/admin/blacklist/flags/{id}/resolve", ResAdmin, Admin, handleResolveBlacklistFlag(d))
	api.handle("POST /api/v1/admin/blacklist/test", ResAdmin, Admin, handleTestBlacklistRule(d))
	api.handle("GET /api/v1/admin/blacklist/export", ResAdmin, Admin, handleExportBlacklist(d))
	api.handle("POST /api/v1/admin/blacklist/import", ResAdmin, Admin, handleImportBlacklist(d))
}

func blacklistRuleResponse(r blacklist.Rule) BlacklistRuleResponse {
	return BlacklistRuleResponse{
		ID: r.ID, Kind: r.Kind, Pattern: r.Pattern, IsRegex: r.IsRegex, Action: r.Action, Note: r.Note,
		CreatedBy: userRef(r.CreatedBy, r.CreatedByUsername), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		HitCount: r.HitCount, LastHitAt: r.LastHitAt,
	}
}

func writeBlacklistError(w http.ResponseWriter, r *http.Request, d Deps, what string, err error) {
	var inv *blacklist.InvalidError
	switch {
	case errors.Is(err, blacklist.ErrNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
	case errors.As(err, &inv) && inv.Pattern:
		WriteError(w, http.StatusBadRequest, CodeInvalidPattern, inv.Msg)
	case errors.As(err, &inv):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, inv.Msg)
	default:
		internalError(w, r, d, what, err)
	}
}

func ruleAuditMeta(r blacklist.Rule) map[string]any {
	return map[string]any{"kind": r.Kind, "pattern": r.Pattern, "is_regex": r.IsRegex, "action": r.Action}
}

// GET /api/v1/admin/blacklist/rules
func handleListBlacklistRules(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rules, err := d.Blacklist.List(r.Context())
		if err != nil {
			internalError(w, r, d, "list blacklist rules", err)
			return
		}
		items := make([]BlacklistRuleResponse, len(rules))
		for i, rule := range rules {
			items[i] = blacklistRuleResponse(rule)
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// POST /api/v1/admin/blacklist/rules {kind, pattern, is_regex, action, note}
func handleCreateBlacklistRule(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req BlacklistRuleRequest
		if !decodeJSON(w, r, 8<<10, &req) {
			return
		}
		in := blacklist.Input{Kind: req.Kind}
		if req.Pattern != nil {
			in.Pattern = *req.Pattern
		}
		if req.IsRegex != nil {
			in.IsRegex = *req.IsRegex
		}
		if req.Action != nil {
			in.Action = *req.Action
		}
		if req.Note != nil {
			in.Note = *req.Note
		}
		rule, err := d.Blacklist.Create(r.Context(), in, auth.UserFromContext(r.Context()).ID)
		if err != nil {
			writeBlacklistError(w, r, d, "create blacklist rule", err)
			return
		}
		logAdmin(d, r, audit.ActionBlacklistRuleCreate, audit.TargetBlacklistRule, rule.ID, ruleAuditMeta(rule))
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusCreated, blacklistRuleResponse(rule))
	}
}

// PATCH /api/v1/admin/blacklist/rules/{id}
func handleUpdateBlacklistRule(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req BlacklistRuleRequest
		if !decodeJSON(w, r, 8<<10, &req) {
			return
		}
		before, rule, err := d.Blacklist.Update(r.Context(), id, blacklist.Patch{
			Kind: req.Kind, Pattern: req.Pattern, IsRegex: req.IsRegex, Action: req.Action, Note: req.Note,
		})
		if err != nil {
			writeBlacklistError(w, r, d, "update blacklist rule", err)
			return
		}
		meta := ruleAuditMeta(rule)
		if before.Pattern != rule.Pattern {
			meta["old_pattern"] = before.Pattern
		}
		if before.Action != rule.Action {
			meta["old_action"] = before.Action
		}
		logAdmin(d, r, audit.ActionBlacklistRuleUpdate, audit.TargetBlacklistRule, rule.ID, meta)
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, blacklistRuleResponse(rule))
	}
}

// DELETE /api/v1/admin/blacklist/rules/{id}
func handleDeleteBlacklistRule(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		rule, err := d.Blacklist.Delete(r.Context(), id)
		if err != nil {
			writeBlacklistError(w, r, d, "delete blacklist rule", err)
			return
		}
		logAdmin(d, r, audit.ActionBlacklistRuleDelete, audit.TargetBlacklistRule, rule.ID, ruleAuditMeta(rule))
		w.WriteHeader(http.StatusNoContent)
	}
}

// GET /api/v1/admin/blacklist/flags?status=open|resolved&cursor=&limit=
func handleListBlacklistFlags(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		open := true
		switch q.Get("status") {
		case "", "open":
		case "resolved":
			open = false
		default:
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "status must be open or resolved")
			return
		}
		limit := 0
		if v := q.Get("limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "limit must be a positive integer")
				return
			}
			limit = n
		}
		rows, next, err := d.Blacklist.ListFlags(r.Context(), open, q.Get("cursor"), limit)
		if err != nil {
			writeBlacklistError(w, r, d, "list blacklist flags", err)
			return
		}
		page := BlacklistFlagPage{Items: make([]BlacklistFlagResponse, len(rows))}
		for i, f := range rows {
			item := BlacklistFlagResponse{
				ID: f.ID,
				Document: BlacklistFlagDocument{
					ID: f.DocumentID, Title: f.DocumentTitle, ProjectID: f.ProjectID, ProjectName: f.ProjectName,
					Dir: notes.JoinDir(f.CollectionSlug, f.Folder), Archived: f.ArchivedAt != nil,
				},
				User: userRef(f.UserID, f.Username), Match: f.MatchText, CreatedAt: f.CreatedAt,
				ResolvedAt: f.ResolvedAt, ResolvedBy: userRef(f.ResolvedBy, f.ResolvedByUsername),
			}
			if f.RuleID != nil {
				if rule, ok := d.Blacklist.Cached(*f.RuleID); ok {
					item.Rule = &BlacklistFlagRule{ID: rule.ID, Pattern: rule.Pattern, IsRegex: rule.IsRegex}
				}
			}
			page.Items[i] = item
		}
		if next != "" {
			page.NextCursor = &next
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, page)
	}
}

// POST /api/v1/admin/blacklist/flags/{id}/resolve
func handleResolveBlacklistFlag(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		resolved, err := d.Blacklist.ResolveFlag(r.Context(), id, auth.UserFromContext(r.Context()).ID)
		if err != nil {
			writeBlacklistError(w, r, d, "resolve blacklist flag", err)
			return
		}
		if resolved {
			logAdmin(d, r, audit.ActionBlacklistFlagResolve, audit.TargetBlacklistFlag, id, nil)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// signupBlocked reports whether a sign-up rule stops an account with email
// and username (either may be "") from r's client IP, and logs it
// (auth/signup_blocked, meta path, kind, rule_id).
func signupBlocked(r *http.Request, d Deps, path, email, username string) bool {
	if d.Blacklist == nil {
		return false
	}
	m := d.Blacklist.CheckSignup(email, username, d.Auth.ClientIP(r))
	if m == nil {
		return false
	}
	d.Blacklist.RecordHit(m.RuleID)
	record(d, r, audit.Entry{
		UserID: audit.Anonymous, Level: audit.Warn, Category: audit.CatAuth, Action: audit.ActionSignupBlocked,
		Meta: map[string]any{"path": path, "kind": m.Kind, "rule_id": m.RuleID},
	})
	return true
}

// logContentFlags records document/content_flagged for each rule a save
// flagged for the first time.
func logContentFlags(d Deps, r *http.Request, doc notes.Document) {
	for _, f := range doc.Flagged {
		record(d, r, audit.Entry{
			Level: audit.Warn, Category: audit.CatDocument, Action: audit.ActionContentFlagged,
			TargetType: "document", TargetID: audit.ID(doc.ID),
			Meta: map[string]any{"title": doc.Title, "rule_id": f.RuleID, "match": f.Text},
		})
	}
}

// writeContentBlocked answers 422 content_blocked and logs document/content_blocked.
func writeContentBlocked(w http.ResponseWriter, r *http.Request, d Deps, e *notes.ContentBlockedError) {
	record(d, r, audit.Entry{
		Level: audit.Warn, Category: audit.CatDocument, Action: audit.ActionContentBlocked, TargetType: "document",
		Meta: map[string]any{"title": e.Title, "rule_id": e.Match.RuleID, "match": e.Match.Text},
	})
	WriteError(w, http.StatusUnprocessableEntity, CodeContentBlocked,
		fmt.Sprintf("the note contains text that is not allowed here: %q", e.Match.Text))
}

// BlacklistTestRequest is POST /api/v1/admin/blacklist/test.
type BlacklistTestRequest struct {
	Kind    string `json:"kind"`
	Pattern string `json:"pattern"`
	IsRegex bool   `json:"is_regex"`
	Input   string `json:"input"`
}

// BlacklistTestResponse: whether the pattern matches the input and what
// matched ("" when it doesn't).
type BlacklistTestResponse struct {
	Match bool   `json:"match"`
	Text  string `json:"text"`
}

// POST /api/v1/admin/blacklist/test {kind, pattern, is_regex, input}:
// matches input like a saved rule would, without saving. Read-only, not
// audit-logged.
func handleTestBlacklistRule(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req BlacklistTestRequest
		if !decodeJSON(w, r, 256<<10, &req) {
			return
		}
		match, text, err := blacklist.Test(req.Kind, req.Pattern, req.IsRegex, req.Input)
		if err != nil {
			writeBlacklistError(w, r, d, "test blacklist rule", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, BlacklistTestResponse{Match: match, Text: text})
	}
}

// BlacklistExportRule is one rule of an export (no ids, creators or
// counters: they belong to the instance).
type BlacklistExportRule struct {
	Kind    string `json:"kind"`
	Pattern string `json:"pattern"`
	IsRegex bool   `json:"is_regex"`
	Action  string `json:"action"`
	Note    string `json:"note"`
}

// BlacklistExport is the export and import format.
// Keep in sync with BlacklistExport in frontend/src/lib/api/types.ts.
type BlacklistExport struct {
	Version int                   `json:"version"` // 1
	Rules   []BlacklistExportRule `json:"rules"`
}

// maxBlacklistImport bounds an import body.
const maxBlacklistImport = 2 << 20

// GET /api/v1/admin/blacklist/export: every rule as JSON (a download).
func handleExportBlacklist(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rules, err := d.Blacklist.List(r.Context())
		if err != nil {
			internalError(w, r, d, "export blacklist", err)
			return
		}
		out := BlacklistExport{Version: blacklist.ExportVersion, Rules: make([]BlacklistExportRule, len(rules))}
		for i, rule := range rules {
			out.Rules[i] = BlacklistExportRule{
				Kind: rule.Kind, Pattern: rule.Pattern, IsRegex: rule.IsRegex, Action: rule.Action, Note: rule.Note,
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Disposition", `attachment; filename="bedocu-blacklist.json"`)
		WriteJSON(w, http.StatusOK, out)
	}
}

// POST /api/v1/admin/blacklist/import {version: 1, rules}: creates the
// rules that don't exist yet (same kind, pattern and is_regex = skipped),
// reports invalid ones, answers {created, skipped, issues}.
func handleImportBlacklist(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req BlacklistExport
		if !decodeJSON(w, r, maxBlacklistImport, &req) {
			return
		}
		if req.Version != blacklist.ExportVersion {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, fmt.Sprintf("unsupported export version %d (want %d)", req.Version, blacklist.ExportVersion))
			return
		}
		in := make([]blacklist.Input, len(req.Rules))
		for i, x := range req.Rules {
			in[i] = blacklist.Input{Kind: x.Kind, Pattern: x.Pattern, IsRegex: x.IsRegex, Action: x.Action, Note: x.Note}
		}
		res, err := d.Blacklist.Import(r.Context(), in, auth.UserFromContext(r.Context()).ID)
		if err != nil {
			writeBlacklistError(w, r, d, "import blacklist", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatAdmin, Action: "blacklist_import",
			Meta: map[string]any{"created": res.Created, "skipped": res.Skipped, "issues": len(res.Issues)},
		})
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, res)
	}
}
