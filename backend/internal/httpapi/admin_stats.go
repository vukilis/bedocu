package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// AdminStatsResponse is the admin dashboard: how many of everything the
// instance holds. Keep in sync with AdminStats in frontend/src/lib/api/types.ts.
type AdminStatsResponse struct {
	Users         int64              `json:"users"`
	UsersDisabled int64              `json:"users_disabled"`
	Roles         int64              `json:"roles"`
	Projects      int64              `json:"projects"`
	Collections   int64              `json:"collections"`
	Folders       int64              `json:"folders"`
	Documents     int64              `json:"documents"`   // active (not archived)
	Shares        int64              `json:"shares"`      // live public links
	Attachments   int64              `json:"attachments"` // all, linked or not
	Archived      int64              `json:"archived"`    // archived documents
	Database      AdminStatsDatabase `json:"database"`
}

// AdminStatsDatabase is the database engine the instance runs on and its
// server version.
type AdminStatsDatabase struct {
	Engine  string `json:"engine"` // sqlite | postgres | mariadb
	Version string `json:"version"`
}

// databaseVersion asks the engine for its version through the read pool.
func databaseVersion(ctx context.Context, c db.Conn) (string, error) {
	q := "SELECT sqlite_version()"
	switch c.Engine() {
	case db.EnginePostgres:
		q = "SHOW server_version" // e.g. "17.2" or "16.4 (Debian 16.4-1.pgdg120+2)"
	case db.EngineMariaDB:
		q = "SELECT VERSION()" // e.g. "11.4.2-MariaDB-ubu2404"
	}
	var v string
	if err := c.QueryRowContext(ctx, q).Scan(&v); err != nil {
		return "", fmt.Errorf("database version: %w", err)
	}
	return trimVersion(c.Engine(), v), nil
}

// trimVersion keeps the version number: Postgres builds may append the
// distribution in parentheses, MariaDB appends "-MariaDB-<build>".
func trimVersion(e db.Engine, v string) string {
	v = strings.TrimSpace(v)
	switch e {
	case db.EnginePostgres:
		if i := strings.IndexByte(v, ' '); i > 0 {
			v = v[:i]
		}
	case db.EngineMariaDB:
		if i := strings.Index(v, "-MariaDB"); i > 0 {
			v = v[:i]
		}
	}
	return v
}

// countFolders counts implicit folders: every distinct path that holds an
// active note, plus each of its parents ("a/b" also means "a").
func countFolders(rows []gen.AdminStatsFoldersRow) int64 {
	type key struct {
		c int64
		f string
	}
	seen := make(map[key]struct{}, len(rows))
	for _, r := range rows {
		if r.CollectionID == nil {
			continue
		}
		for f := r.Folder; f != ""; {
			k := key{*r.CollectionID, f}
			if _, ok := seen[k]; ok {
				break // its parents are counted already
			}
			seen[k] = struct{}{}
			i := strings.LastIndexByte(f, '/')
			if i < 0 {
				break
			}
			f = f[:i]
		}
	}
	return int64(len(seen))
}

// GET /api/v1/admin/stats: instance-wide counts for the admin dashboard.
func handleAdminStats(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		c, err := d.DB.Read.AdminStatsCounts(ctx, time.Now().UnixMilli())
		if err != nil {
			internalError(w, r, d, "admin stats", err)
			return
		}
		fs, err := d.DB.Read.AdminStatsFolders(ctx)
		if err != nil {
			internalError(w, r, d, "admin stats folders", err)
			return
		}
		ver, err := databaseVersion(ctx, d.DB.Reader())
		if err != nil {
			internalError(w, r, d, "admin stats", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, AdminStatsResponse{
			Users: c.Users, UsersDisabled: c.UsersDisabled, Roles: c.Roles,
			Projects: c.Projects, Collections: c.Collections, Folders: countFolders(fs),
			Documents: c.Documents, Shares: c.Shares, Attachments: c.Attachments, Archived: c.Archived,
			Database: AdminStatsDatabase{Engine: string(d.DB.Engine()), Version: ver},
		})
	}
}
