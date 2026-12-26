package httpapi

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/ssoproviders"
)

// The admin dashboard's live counts, activity chart and warnings (v6.0.0),
// part of GET /api/v1/admin/stats (admin_stats.go).

// activityDays is how many UTC days the activity chart covers (today last).
const activityDays = 30

const dayMs = int64(24 * time.Hour / time.Millisecond)

// AdminActivityDay is one UTC day of the dashboard's activity chart.
// Keep in sync with AdminActivityDay in frontend/src/lib/api/types.ts.
type AdminActivityDay struct {
	Day     string `json:"day"`      // YYYY-MM-DD (UTC)
	SignIns int64  `json:"sign_ins"` // auth/login entries
	Created int64  `json:"created"`  // document/create entries
	Edited  int64  `json:"edited"`   // distinct notes with a document/update entry
}

// AdminWarning is something on the instance that needs an admin's attention.
// Keep in sync with AdminWarning in frontend/src/lib/api/types.ts.
type AdminWarning struct {
	// Code: sso_provider_error | secret_key_missing | mail_unavailable |
	// blacklist_flags_open | documents_missing | single_admin |
	// webhook_events_dropped.
	Code    string `json:"code"`
	Message string `json:"message"`
	Count   *int64 `json:"count,omitempty"`
}

// Warning codes.
const (
	WarnSSOProviderError   = "sso_provider_error"
	WarnSecretKeyMissing   = "secret_key_missing"
	WarnMailUnavailable    = "mail_unavailable"
	WarnBlacklistFlagsOpen = "blacklist_flags_open"
	WarnDocumentsMissing   = "documents_missing"
	WarnSingleAdmin        = "single_admin"
	WarnWebhooksDropped    = "webhook_events_dropped"
)

// dashboardExtras are the v6.0.0 additions to the stats answer.
type dashboardExtras struct {
	SessionsActive int64
	LocksActive    int64
	Activity       []AdminActivityDay
	Warnings       []AdminWarning
}

// loadDashboardExtras gathers the live counts, the activity of the last
// activityDays UTC days up to now and the warnings.
func loadDashboardExtras(ctx context.Context, d Deps, now time.Time) (dashboardExtras, error) {
	var out dashboardExtras
	nowMs := now.UnixMilli()
	idleAfter := int64(-1)
	if d.Config != nil && d.Config.Auth.SessionIdleTimeout > 0 {
		idleAfter = nowMs - d.Config.Auth.SessionIdleTimeout.Milliseconds()
	}
	c, err := d.DB.Read.AdminDashboardCounts(ctx, gen.AdminDashboardCountsParams{Now: nowMs, IdleAfter: idleAfter})
	if err != nil {
		return out, fmt.Errorf("dashboard counts: %w", err)
	}
	out.SessionsActive = c.SessionsActive
	if d.Locks != nil {
		out.LocksActive = int64(d.Locks.Count())
	}
	if out.Activity, err = loadActivity(ctx, d.DB.Reader(), now); err != nil {
		return out, err
	}
	out.Warnings, err = dashboardWarnings(ctx, d, c)
	return out, err
}

// activitySQL counts, per UTC day since ?, sign-ins, created notes and
// edited notes (distinct). The day is created_at / dayMs with integer
// division (MariaDB's / is decimal, so it uses DIV). Uses
// audit_logs_created_at for the range.
func activitySQL(e db.Engine) string {
	day := "l.created_at / " + strconv.FormatInt(dayMs, 10)
	if e == db.EngineMariaDB {
		day = "l.created_at DIV " + strconv.FormatInt(dayMs, 10)
	}
	return `SELECT ` + day + ` AS day,
       COUNT(CASE WHEN l.category = 'auth' AND l.action = 'login' THEN 1 END) AS sign_ins,
       COUNT(CASE WHEN l.category = 'document' AND l.action = 'create' THEN 1 END) AS created,
       COUNT(DISTINCT CASE WHEN l.category = 'document' AND l.action = 'update' THEN l.target_id END) AS edited
FROM audit_logs l
WHERE l.created_at >= ?
  AND ((l.category = 'auth' AND l.action = 'login')
       OR (l.category = 'document' AND l.action IN ('create', 'update')))
GROUP BY 1`
}

// loadActivity returns activityDays days, oldest first, the last one being
// now's UTC day; days without entries are zeros.
func loadActivity(ctx context.Context, c db.Conn, now time.Time) ([]AdminActivityDay, error) {
	today := now.UnixMilli() / dayMs
	first := today - activityDays + 1
	out := make([]AdminActivityDay, activityDays)
	for i := range out {
		out[i].Day = time.UnixMilli((first + int64(i)) * dayMs).UTC().Format(time.DateOnly)
	}
	rows, err := c.QueryContext(ctx, activitySQL(c.Engine()), first*dayMs)
	if err != nil {
		return nil, fmt.Errorf("dashboard activity: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var day, signIns, created, edited int64
		if err := rows.Scan(&day, &signIns, &created, &edited); err != nil {
			return nil, fmt.Errorf("dashboard activity: %w", err)
		}
		if i := day - first; i >= 0 && i < activityDays { // entries dated in the future are left out
			out[i].SignIns, out[i].Created, out[i].Edited = signIns, created, edited
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("dashboard activity: %w", err)
	}
	return out, nil
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func count(n int64) *int64 { return &n }

// dashboardWarnings lists what needs attention, most urgent first.
func dashboardWarnings(ctx context.Context, d Deps, c gen.AdminDashboardCountsRow) ([]AdminWarning, error) {
	out := []AdminWarning{}

	if d.SSO != nil {
		list, err := d.SSO.List(ctx)
		if err != nil {
			return nil, fmt.Errorf("dashboard providers: %w", err)
		}
		keyless := !d.SSO.KeyConfigured()
		var broken, locked int64
		for _, p := range list {
			// A GUI provider with a stored secret but no key is reported as
			// secret_key_missing, not twice.
			if keyless && p.Source() == ssoproviders.SourceGUI && p.HasSecret {
				locked++
				continue
			}
			if p.Status == ssoproviders.StatusError {
				broken++
			}
		}
		if locked > 0 {
			out = append(out, AdminWarning{
				Code: WarnSecretKeyMissing, Count: count(locked),
				Message: fmt.Sprintf("BEDOCU_SECRET_KEY is not set, so %d SSO %s with a stored client secret can't be used.",
					locked, plural(locked, "provider", "providers")),
			})
		}
		if broken > 0 {
			out = append(out, AdminWarning{
				Code: WarnSSOProviderError, Count: count(broken),
				Message: fmt.Sprintf("%d SSO %s can't sign anyone in.", broken, plural(broken, "provider", "providers")),
			})
		}
	}

	// Mail: configured (startup refuses email methods without it) and the
	// last delivery worked. No SMTP probe here: Admin → Authentication has it.
	methods := enabledMethods(d)
	if slices.Contains(methods, config.MethodEmailCode) || slices.Contains(methods, config.MethodMagicLink) {
		switch fl := d.Mail.LastFailure(); {
		case !mailOn(d):
			out = append(out, AdminWarning{
				Code:    WarnMailUnavailable,
				Message: "Email sign-in is enabled in BEDOCU_AUTH_METHODS, but mail is not configured (BEDOCU_SMTP_HOST or BEDOCU_MAIL_DEV).",
			})
		case fl != nil:
			out = append(out, AdminWarning{
				Code: WarnMailUnavailable,
				Message: fmt.Sprintf("Email sign-in is enabled, but the last email (%s UTC) could not be sent: %s",
					fl.At.UTC().Format("2006-01-02 15:04"), fl.Err),
			})
		}
	}
	if n := c.AdminsActive; n == 1 {
		out = append(out, AdminWarning{
			Code:    WarnSingleAdmin,
			Message: "There is only one active admin. If that account is lost, only the bedocu reset-admin command gets you back in.",
		})
	}
	if n := c.BlacklistFlagsOpen; n > 0 {
		out = append(out, AdminWarning{
			Code: WarnBlacklistFlagsOpen, Count: count(n),
			Message: fmt.Sprintf("%d blacklist %s waiting for review.", n, plural(n, "flag is", "flags are")),
		})
	}
	if n := c.DocumentsMissing; n > 0 {
		out = append(out, AdminWarning{
			Code: WarnDocumentsMissing, Count: count(n),
			Message: fmt.Sprintf("%d %s no file under notes/ (removed outside bedocu?).", n, plural(n, "document has", "documents have")),
		})
	}
	if n := d.Webhooks.Dropped(); n > 0 {
		out = append(out, AdminWarning{
			Code: WarnWebhooksDropped, Count: count(n),
			Message: fmt.Sprintf("%d %s never sent to webhooks since the last start: there were too many at once, or the database was busy.",
				n, plural(n, "event was", "events were")),
		})
	}
	return out, nil
}
