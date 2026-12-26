package httpapi

import (
	"errors"
	"maps"
	"net"
	"net/http"
	"strconv"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
)

// record queues an audit log entry for request r: the request's user (unless
// e.UserID is set) and client IP are filled in, and for a Bearer request
// what it authenticated with (meta "via", "via_key"). A nil d.Audit is a
// no-op.
func record(d Deps, r *http.Request, e audit.Entry) {
	if d.Audit == nil {
		return
	}
	if e.UserID == 0 {
		if u := auth.UserFromContext(r.Context()); u != nil {
			e.UserID = u.ID
		}
	}
	if e.IP == "" {
		e.IP = clientIP(d, r)
	}
	if c := auth.CredentialFromContext(r.Context()); c != nil {
		meta := make(map[string]any, len(e.Meta)+2)
		maps.Copy(meta, e.Meta)
		meta["via"], meta["via_key"] = c.Kind, c.Label
		e.Meta = meta
	}
	d.Audit.Log(e)
}

// clientIP is the real client IP (honoring BEDOCU_TRUSTED_PROXIES).
func clientIP(d Deps, r *http.Request) string {
	if d.Auth != nil {
		if ip := d.Auth.ClientIP(r); ip.IsValid() {
			return ip.String()
		}
		return ""
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// LogEntryResponse is one audit log entry.
// Keep in sync with LogEntry in frontend/src/lib/api/types.ts.
type LogEntryResponse struct {
	ID         int64    `json:"id"`
	User       *UserRef `json:"user" doc:"null = nobody signed in or a deleted user"`
	CreatedAt  int64    `json:"created_at"`
	Level      string   `json:"level" enum:"$log_level"`
	Category   string   `json:"category" doc:"Area" enum:"$log_area"`
	Action     string   `json:"action"`
	TargetType string   `json:"target_type" doc:"What it was done to, e.g. document"`
	TargetID   string   `json:"target_id"`
	IP         string   `json:"ip"`
	Meta       any      `json:"meta" doc:"An object with more details, different for every action"`
}

func registerLogRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/me/logs", ResMe, Self, handleListLogs(d, false),
		doc("List your activity", returns(Page[LogEntryResponse]{}), paged(audit.MaxPageSize, audit.MaxPageSize),
			query("from", "integer", "Not before this time, unix time in milliseconds"), query("to", "integer", "Not after this time, unix time in milliseconds"),
			queryOf("level", "$log_level", "Only this level"), queryOf("category", "$log_area", "Only this area"),
			query("action", "string", "Only this action, e.g. `create`"),
			detail("Your entries in the activity log, newest first.")))
	api.handle("GET /api/v1/admin/logs", ResAdmin, Admin, handleListLogs(d, true))
	api.handle("GET /api/v1/admin/logs/export", ResAdmin, Admin, handleExportLogs(d))
}

// parseLogFilter reads the log filters of r: ?from=&to= (unix ms, inclusive)
// &level=&category=&action=&cursor=&limit=, and for admins &user_id= (else
// the caller's own entries). On a bad value it answers 400 and returns false.
func parseLogFilter(w http.ResponseWriter, r *http.Request, admin bool) (audit.Filter, bool) {
	q := r.URL.Query()
	f := audit.Filter{
		Level: audit.Level(q.Get("level")), Category: audit.Category(q.Get("category")),
		Action: q.Get("action"), Cursor: q.Get("cursor"), Limit: audit.MaxPageSize,
	}
	num := func(name string, dst *int64) bool {
		s := q.Get(name)
		if s == "" {
			return true
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, name+" must be a non-negative integer")
			return false
		}
		*dst = n
		return true
	}
	var limit int64
	if !num("from", &f.From) || !num("to", &f.To) || !num("limit", &limit) {
		return f, false
	}
	if limit > 0 {
		f.Limit = int(min(limit, audit.MaxPageSize))
	}
	if admin {
		if !num("user_id", &f.UserID) {
			return f, false
		}
	} else {
		f.UserID = auth.UserFromContext(r.Context()).ID
	}
	if audit.ValidateFilter(f) != nil {
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid filter")
		return f, false
	}
	return f, true
}

// GET /api/v1/me/logs and /api/v1/admin/logs (filters: parseLogFilter).
// The admin variant lists every user, or one with ?user_id=.
func handleListLogs(d Deps, admin bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, ok := parseLogFilter(w, r, admin)
		if !ok {
			return
		}
		list, next, err := d.Audit.List(r.Context(), f)
		if err != nil {
			if errors.Is(err, audit.ErrInvalidFilter) {
				WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid filter or cursor")
				return
			}
			internalError(w, r, d, "list logs", err)
			return
		}
		items := make([]LogEntryResponse, len(list))
		for i, e := range list {
			items[i] = LogEntryResponse{
				ID: e.ID, User: userRef(e.UserID, e.Username), CreatedAt: e.CreatedAt, Level: string(e.Level),
				Category: string(e.Category), Action: e.Action, TargetType: e.TargetType, TargetID: e.TargetID,
				IP: e.IP, Meta: e.Meta,
			}
		}
		writePage(w, items, next)
	}
}
