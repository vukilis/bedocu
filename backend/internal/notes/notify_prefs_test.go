package notes

import (
	"context"
	"testing"

	"github.com/vukilis/bedocu/internal/db/gen"
)

// TestNotifyPreferences: notify_mention / notify_change = off (the user's
// preference, else the config default) suppresses the notification.
func TestNotifyPreferences(t *testing.T) {
	tests := []struct {
		name        string
		defaultOff  bool
		pref        *string // the admin's notify_mention and notify_change; nil = no row
		wantNotices bool
	}{
		{"default in_app, no row", false, nil, true},
		{"default in_app, pref off", false, ptrTo("off"), false},
		{"default off, no row", true, nil, false},
		{"default off, pref in_app", true, ptrTo("in_app"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			e, _ := refsEnv(t)
			e.svc.opts.NotifyMentionOff, e.svc.opts.NotifyChangeOff = tt.defaultOff, tt.defaultOff
			if tt.pref != nil {
				if _, err := e.d.Writer().ExecContext(ctx,
					`INSERT INTO user_preferences (user_id, notify_mention, notify_change, updated_at) VALUES (?, ?, ?, 1)`,
					e.admin, *tt.pref, *tt.pref); err != nil {
					t.Fatal(err)
				}
			}
			p, err := e.svc.CreateProject(ctx, e.user, "Alice")
			if err != nil {
				t.Fatal(err)
			}
			doc, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: p.ID}, Title: "N", Content: "hi @admin"})
			if err != nil {
				t.Fatal(err)
			}
			if err := e.d.Write.SubscribeDocument(ctx, gen.SubscribeDocumentParams{UserID: e.admin, DocumentID: doc.ID, Now: 1}); err != nil {
				t.Fatal(err)
			}
			if _, err := e.svc.UpdateDocument(ctx, e.user, doc.ID, doc.Version, UpdateInput{Title: "N", Content: "hi @admin, changed"}); err != nil {
				t.Fatal(err)
			}
			for _, kind := range []string{"mention", "change"} {
				var n int
				if err := e.d.Reader().QueryRowContext(ctx,
					`SELECT COUNT(*) FROM notifications WHERE user_id = ? AND kind = ?`, e.admin, kind).Scan(&n); err != nil {
					t.Fatal(err)
				}
				if want := tt.wantNotices; (n > 0) != want {
					t.Errorf("%s notifications = %d, want any = %v", kind, n, want)
				}
			}
		})
	}
}

func ptrTo[T any](v T) *T { return &v }
