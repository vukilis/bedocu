package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestActivitySQL(t *testing.T) {
	if q := activitySQL(db.EngineMariaDB); !strings.Contains(q, "DIV 86400000") {
		t.Errorf("mariadb must divide with DIV: %s", q)
	}
	for _, e := range []db.Engine{db.EngineSQLite, db.EnginePostgres} {
		if q := activitySQL(e); !strings.Contains(q, "/ 86400000") {
			t.Errorf("%s: %s", e, q)
		}
	}
}

func warningCodes(ws []AdminWarning) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = w.Code
	}
	return out
}

func TestDashboardWarnings(t *testing.T) {
	email := config.Default()
	email.Auth.Methods = []string{config.MethodPassword, config.MethodEmailCode}
	for _, tc := range []struct {
		name string
		cfg  *config.Config
		c    gen.AdminDashboardCountsRow
		want []string
	}{
		{"all good", nil, gen.AdminDashboardCountsRow{AdminsActive: 2}, []string{}},
		{"single admin", nil, gen.AdminDashboardCountsRow{AdminsActive: 1}, []string{WarnSingleAdmin}},
		{"email without mail", &email, gen.AdminDashboardCountsRow{AdminsActive: 3}, []string{WarnMailUnavailable}},
		{"flags and missing files", nil, gen.AdminDashboardCountsRow{AdminsActive: 2, BlacklistFlagsOpen: 2, DocumentsMissing: 1},
			[]string{WarnBlacklistFlagsOpen, WarnDocumentsMissing}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := dashboardWarnings(context.Background(), Deps{Config: tc.cfg}, tc.c)
			if err != nil {
				t.Fatal(err)
			}
			if codes := warningCodes(got); !slices.Equal(codes, tc.want) {
				t.Fatalf("warnings = %v, want %v", codes, tc.want)
			}
			for _, w := range got {
				if w.Message == "" {
					t.Fatalf("%s has no message", w.Code)
				}
				countable := w.Code == WarnBlacklistFlagsOpen || w.Code == WarnDocumentsMissing
				if countable != (w.Count != nil) {
					t.Fatalf("%s count = %v", w.Code, w.Count)
				}
			}
		})
	}
}

func TestAdminStatsDashboard(t *testing.T) {
	e := newAccountEnv(t) // admin, alice and bob signed in (3 sign-ins)
	ctx := context.Background()
	cat := e.createProject(t, "alice", "Notes")
	a := e.createDocument(t, "alice", cat.ID, "A", "x")
	b := e.createDocument(t, "alice", cat.ID, "B", "x")
	// Two explicit saves of A and one of B: two edited notes.
	for i, s := range []struct {
		id      int64
		version int
	}{{a.ID, 1}, {a.ID, 2}, {b.ID, 1}} {
		wantStatus(t, e.as("alice", http.MethodPut, fmt.Sprintf("/api/v1/documents/%d", s.id),
			fmt.Sprintf(`{"title":"T%d","content":"y%d"}`, i, i), withHeader("If-Match", fmt.Sprint(s.version))), http.StatusOK, "")
	}
	// An old entry outside the 30 days is left out.
	if _, err := e.db.Writer().ExecContext(ctx,
		"INSERT INTO audit_logs (created_at, level, category, action, target_type, target_id, ip, meta_json) VALUES (?, 'info', 'auth', 'login', '', '', '', '{}')",
		time.Now().Add(-40*24*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	// A missing file and an open blacklist flag.
	if _, err := e.db.Writer().ExecContext(ctx, "UPDATE documents SET missing_at = ? WHERE id = ?", time.Now().UnixMilli(), b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Writer().ExecContext(ctx,
		"INSERT INTO blacklist_flags (document_id, match_text, created_at) VALUES (?, 'x', ?)", a.ID, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := e.audit.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	before := time.Now().UTC().Format(time.DateOnly)
	rec := e.as("admin", http.MethodGet, "/api/v1/admin/stats", "")
	wantStatus(t, rec, http.StatusOK, "")
	got := decodeBody[AdminStatsResponse](t, rec)
	if got.SessionsActive != 3 || got.LocksActive != 0 {
		t.Fatalf("sessions %d, locks %d; want 3, 0", got.SessionsActive, got.LocksActive)
	}
	if len(got.Activity) != activityDays {
		t.Fatalf("activity has %d days", len(got.Activity))
	}
	after := time.Now().UTC().Format(time.DateOnly)
	if last := got.Activity[activityDays-1].Day; last != before && last != after {
		t.Fatalf("last day %s, want today (%s)", last, after)
	}
	var sum AdminActivityDay
	for i, d := range got.Activity {
		if i > 0 && d.Day <= got.Activity[i-1].Day {
			t.Fatalf("days not ascending at %d: %v", i, got.Activity)
		}
		sum.SignIns += d.SignIns
		sum.Created += d.Created
		sum.Edited += d.Edited
	}
	if sum.SignIns != 3 || sum.Created != 2 || sum.Edited != 2 {
		t.Fatalf("activity totals = %+v, want 3 sign-ins, 2 created, 2 edited", sum)
	}
	if codes := warningCodes(got.Warnings); !slices.Equal(codes, []string{WarnSingleAdmin, WarnBlacklistFlagsOpen, WarnDocumentsMissing}) {
		t.Fatalf("warnings = %v", codes)
	}

	// A signed-out session no longer counts.
	wantStatus(t, e.as("bob", http.MethodPost, "/api/v1/auth/logout", ""), http.StatusNoContent, "")
	got = decodeBody[AdminStatsResponse](t, e.as("admin", http.MethodGet, "/api/v1/admin/stats", ""))
	if got.SessionsActive != 2 {
		t.Fatalf("after logout: %d sessions", got.SessionsActive)
	}
}
