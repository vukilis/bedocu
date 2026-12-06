package httpapi

import (
	"errors"
	"net"
	"net/http"
	"strconv"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
)

// record queues an audit log entry for request r: the request's user (unless
// e.UserID is set) and client IP are filled in. A nil d.Audit is a no-op.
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
	User       *UserRef `json:"user"` // null = anonymous / system / deleted user
	CreatedAt  int64    `json:"created_at"`
	Level      string   `json:"level"`
	Category   string   `json:"category"`
	Action     string   `json:"action"`
	TargetType string   `json:"target_type"`
	TargetID   string   `json:"target_id"`
	IP         string   `json:"ip"`
	Meta       any      `json:"meta"`
}

func registerLogRoutes(api *http.ServeMux, d Deps) {
	api.HandleFunc("GET /api/v1/me/logs", handleListLogs(d, false))
	api.Handle("GET /api/v1/admin/logs", auth.RequireAdmin(handleListLogs(d, true)))
}

// GET /api/v1/me/logs and /api/v1/admin/logs
// ?from=&to= (unix ms, inclusive) &level=&category=&cursor=&limit=
// The admin variant lists every user, or one with ?user_id=.
func handleListLogs(d Deps, admin bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		f := audit.Filter{
			Level: audit.Level(q.Get("level")), Category: audit.Category(q.Get("category")),
			Cursor: q.Get("cursor"), Limit: audit.MaxPageSize,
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
			return
		}
		if limit > 0 {
			f.Limit = int(min(limit, audit.MaxPageSize))
		}
		if admin {
			if !num("user_id", &f.UserID) {
				return
			}
		} else {
			f.UserID = auth.UserFromContext(r.Context()).ID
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
		var nextCursor *string
		if next != "" {
			nextCursor = &next
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor})
	}
}
