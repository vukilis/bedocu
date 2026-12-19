package httpapi

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
)

// logsExportBatchDeadline is how long writing one batch of the log export
// may take (the server's write timeout would cut a large export short).
const logsExportBatchDeadline = 2 * time.Minute

// logsCSVHeader is the first row of the log export.
var logsCSVHeader = []string{
	"id", "time", "user_id", "username", "level", "category", "action", "target_type", "target_id", "ip", "meta",
}

// csvCell keeps a spreadsheet from reading a cell as a formula: text that
// starts with = + - @ or a tab/CR gets a leading apostrophe (OWASP CSV
// injection advice). Log text holds user input (usernames, titles in meta).
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// logCSVRow is one entry as a CSV row (logsCSVHeader order). The time is
// RFC 3339 in UTC with milliseconds; meta is the stored JSON.
func logCSVRow(e audit.Record) []string {
	uid := ""
	if e.UserID != nil {
		uid = strconv.FormatInt(*e.UserID, 10)
	}
	return []string{
		strconv.FormatInt(e.ID, 10),
		time.UnixMilli(e.CreatedAt).UTC().Format("2006-01-02T15:04:05.000Z07:00"),
		uid, csvCell(e.Username), string(e.Level), string(e.Category), csvCell(e.Action),
		csvCell(e.TargetType), csvCell(e.TargetID), csvCell(e.IP), csvCell(string(e.Meta)),
	}
}

// GET /api/v1/admin/logs/export: streams every entry matching the admin log
// filters (parseLogFilter; cursor and limit are ignored) as CSV, newest
// first, without a temp file or a row cap. Audit admin/logs_export.
func handleExportLogs(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, ok := parseLogFilter(w, r, true)
		if !ok {
			return
		}
		f.Cursor, f.Limit = "", 0

		h := w.Header()
		h.Set("Content-Type", "text/csv; charset=utf-8")
		h.Set("Content-Disposition", `attachment; filename="bedocu-logs-`+time.Now().UTC().Format("2006-01-02")+`.csv"`)
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		rc := http.NewResponseController(w)
		cw := csv.NewWriter(w)
		rows := 0
		err := cw.Write(logsCSVHeader)
		if err == nil {
			err = d.Audit.Each(r.Context(), f, func() {
				if rows > 0 {
					cw.Flush()
					_ = rc.Flush()
				}
				_ = rc.SetWriteDeadline(time.Now().Add(logsExportBatchDeadline))
			}, func(e audit.Record) error {
				rows++
				return cw.Write(logCSVRow(e))
			})
		}
		cw.Flush()
		if err == nil {
			err = cw.Error()
		}

		meta := logFilterMeta(f)
		meta["rows"] = rows
		if err != nil {
			// Headers are gone: the client sees a truncated download.
			d.Logger.ErrorContext(r.Context(), "logs export", "err", err)
			meta["error"] = "interrupted"
			record(d, r, audit.Entry{Level: audit.Error, Category: audit.CatAdmin, Action: audit.ActionLogsExport, Meta: meta})
			return
		}
		record(d, r, audit.Entry{Category: audit.CatAdmin, Action: audit.ActionLogsExport, Meta: meta})
	}
}

// logFilterMeta lists the filters that are set (for the export's audit entry).
func logFilterMeta(f audit.Filter) map[string]any {
	m := map[string]any{}
	if f.UserID > 0 {
		m["user_id"] = f.UserID
	}
	if f.From > 0 {
		m["from"] = f.From
	}
	if f.To > 0 {
		m["to"] = f.To
	}
	if f.Level != "" {
		m["level"] = string(f.Level)
	}
	if f.Category != "" {
		m["category"] = string(f.Category)
	}
	if f.Action != "" {
		m["action"] = f.Action
	}
	return m
}
