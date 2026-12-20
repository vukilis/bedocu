package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

// calendarEnv: alice's project Alpha with notes at fixed times, one of
// them archived, and bob's private project Bravo with one note.
type calendarEnv struct {
	*notesEnv
	alpha, bravo       int64
	a1, a2, a3, a5, b1 int64
	dec1, jan1         int64
}

func newCalendarEnv(t *testing.T) *calendarEnv {
	t.Helper()
	e := newNotesEnv(t)
	c := &calendarEnv{notesEnv: e}
	at := func(day, hour, minute int) int64 {
		return time.Date(2026, 12, day, hour, minute, 0, 0, time.UTC).UnixMilli()
	}
	c.dec1, c.jan1 = at(1, 0, 0), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	c.alpha = e.createProject(t, "alice", "Alpha").ID
	c.bravo = e.createProject(t, "bob", "Bravo").ID
	set := func(id, created, updated int64) {
		t.Helper()
		if _, err := e.db.Writer().ExecContext(t.Context(), `UPDATE documents SET created_at = ?, updated_at = ? WHERE id = ?`, created, updated, id); err != nil {
			t.Fatal(err)
		}
	}
	c.a1 = e.createDocument(t, "alice", c.alpha, "A one", "x").ID
	c.a2 = e.createDocument(t, "alice", c.alpha, "A two", "x").ID
	c.a3 = e.createDocument(t, "alice", c.alpha, "A three", "x").ID
	a4 := e.createDocument(t, "alice", c.alpha, "A four", "x").ID
	c.a5 = e.createDocument(t, "alice", c.alpha, "A five", "x").ID
	c.b1 = e.createDocument(t, "bob", c.bravo, "B one", "x").ID
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", a4), ""), http.StatusNoContent, "")
	set(c.a1, at(1, 10, 0), at(1, 10, 0))
	set(c.a2, at(1, 23, 30), at(1, 23, 30)) // Dec 2, 00:30 in Belgrade
	set(c.a3, at(3, 12, 0), at(10, 12, 0))
	set(a4, at(2, 12, 0), at(2, 12, 0))
	set(c.a5, at(1, 10, 0), at(1, 10, 0)) // same time as a1: id breaks the tie
	set(c.b1, at(1, 9, 0), at(1, 9, 0))
	return c
}

func TestDocumentCalendar(t *testing.T) {
	c := newCalendarEnv(t)
	days := func(user, query string) map[string]int {
		t.Helper()
		rec := c.as(user, http.MethodGet, "/api/v1/documents/calendar?"+query, "")
		wantStatus(t, rec, http.StatusOK, "")
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
		}
		return decodeBody[CalendarDays](t, rec).Days
	}
	month := fmt.Sprintf("from=%d&to=%d", c.dec1, c.dec1+31*24*3600*1000)
	tests := []struct {
		name, user, query string
		want              map[string]int
	}{
		{"created, UTC, archived and hidden left out", "alice", month, map[string]int{"2026-12-01": 3, "2026-12-03": 1}},
		{"created explicitly", "alice", month + "&field=created", map[string]int{"2026-12-01": 3, "2026-12-03": 1}},
		{"Belgrade moves 23:30 UTC to the next day", "alice", month + "&tz=" + url.QueryEscape("Europe/Belgrade"),
			map[string]int{"2026-12-01": 2, "2026-12-02": 1, "2026-12-03": 1}},
		{"unknown zone is UTC", "alice", month + "&tz=Mars/Olympus", map[string]int{"2026-12-01": 3, "2026-12-03": 1}},
		{"updated", "alice", month + "&field=updated", map[string]int{"2026-12-01": 3, "2026-12-10": 1}},
		{"modified: changed after creation only", "alice", month + "&field=modified", map[string]int{"2026-12-10": 1}},
		{"any: created and modified days", "alice", month + "&field=any", map[string]int{"2026-12-01": 3, "2026-12-03": 1, "2026-12-10": 1}},
		{"to is exclusive", "alice", fmt.Sprintf("from=%d&to=%d", c.dec1, c.dec1+(10*3600*1000)), map[string]int{}},
		{"admin sees every project", "admin", month, map[string]int{"2026-12-01": 4, "2026-12-03": 1}},
		{"project filter", "admin", month + fmt.Sprintf("&project_id=%d", c.bravo), map[string]int{"2026-12-01": 1}},
		{"bob sees only his own", "bob", month, map[string]int{"2026-12-01": 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := days(tt.user, tt.query); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
	rec := c.as("alice", http.MethodGet, "/api/v1/documents/calendar?"+month+"&field=updated&tz=UTC", "")
	if !strings.Contains(rec.Body.String(), `{"days":{`) {
		t.Fatalf("body = %s", rec.Body)
	}

	for _, q := range []string{
		"",
		fmt.Sprintf("from=%d", c.dec1),
		fmt.Sprintf("from=%d&to=%d", c.dec1, c.dec1),
		fmt.Sprintf("from=%d&to=%d", c.dec1, c.dec1+63*24*3600*1000),
		fmt.Sprintf("from=x&to=%d", c.dec1),
		month + "&field=deleted",
		month + "&project_id=x",
	} {
		wantStatus(t, c.as("alice", http.MethodGet, "/api/v1/documents/calendar?"+q, ""), http.StatusBadRequest, CodeBadRequest)
	}
	wantStatus(t, c.as("alice", http.MethodGet, "/api/v1/documents/calendar?"+month+fmt.Sprintf("&project_id=%d", c.bravo), ""), http.StatusNotFound, CodeNotFound)
	wantStatus(t, c.do(http.MethodGet, "/api/v1/documents/calendar?"+month, ""), http.StatusUnauthorized, "")

	// A view binding is enough (counts of titles only).
	c.grantView(t, "alice", c.bravo)
	if got := days("alice", month); !reflect.DeepEqual(got, map[string]int{"2026-12-01": 4, "2026-12-03": 1}) {
		t.Fatalf("with view access: %v", got)
	}
	if got := days("alice", month+fmt.Sprintf("&project_id=%d", c.bravo)); !reflect.DeepEqual(got, map[string]int{"2026-12-01": 1}) {
		t.Fatalf("with view access, project filter: %v", got)
	}
}

func TestRecentDocumentsRange(t *testing.T) {
	c := newCalendarEnv(t)
	page := func(user, query string) RecentList {
		t.Helper()
		rec := c.as(user, http.MethodGet, "/api/v1/documents/recent?"+query, "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[RecentList](t, rec)
	}
	ids := func(l RecentList) []int64 {
		out := []int64{}
		for _, it := range l.Items {
			out = append(out, it.ID)
		}
		return out
	}
	rng := fmt.Sprintf("from=%d&to=%d", c.dec1, c.jan1)
	tests := []struct {
		name, user, query string
		want              []int64
	}{
		{"created default, newest first, ties by id", "alice", rng, []int64{c.a3, c.a2, c.a5, c.a1}},
		{"updated", "alice", rng + "&field=updated", []int64{c.a3, c.a2, c.a5, c.a1}},
		{"updated narrow", "alice", fmt.Sprintf("from=%d&to=%d&field=updated", c.dec1+11*3600*1000, c.jan1), []int64{c.a3, c.a2}},
		{"created narrow", "alice", fmt.Sprintf("from=%d&to=%d&field=created", c.dec1+11*3600*1000, c.jan1), []int64{c.a3, c.a2}},
		{"bob", "bob", rng, []int64{c.b1}},
		{"any", "alice", rng + "&field=any", []int64{c.a3, c.a2, c.a5, c.a1}},
		{"modified", "alice", rng + "&field=modified", []int64{c.a3}},
		{"any: created in range, modified after it", "alice", fmt.Sprintf("from=%d&to=%d&field=any", c.dec1+11*3600*1000, c.dec1+5*24*3600*1000), []int64{c.a3, c.a2}},
		{"admin, project filter", "admin", rng + fmt.Sprintf("&project_id=%d", c.bravo), []int64{c.b1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := page(tt.user, tt.query)
			if got := ids(l); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			if l.NextCursor != nil {
				t.Fatalf("next_cursor = %q", *l.NextCursor)
			}
		})
	}

	// Paging one row at a time walks the same order, ties included.
	for _, field := range []string{"created", "updated", "any"} {
		var got []int64
		q := rng + "&limit=1&field=" + field
		for range 10 {
			l := page("alice", q)
			got = append(got, ids(l)...)
			if l.NextCursor == nil {
				break
			}
			q = rng + "&limit=1&field=" + field + "&cursor=" + url.QueryEscape(*l.NextCursor)
		}
		if want := []int64{c.a3, c.a2, c.a5, c.a1}; !reflect.DeepEqual(got, want) {
			t.Fatalf("%s pages = %v, want %v", field, got, want)
		}
	}
	l := page("alice", rng+"&limit=3")
	if len(l.Items) != 3 || l.NextCursor == nil {
		t.Fatalf("limit 3 = %v, %v", ids(l), l.NextCursor)
	}
	if l = page("alice", rng+"&limit=4"); len(l.Items) != 4 || l.NextCursor != nil {
		t.Fatalf("limit 4 = %v, %v", ids(l), l.NextCursor)
	}

	// Rows carry who created the note and when.
	it := page("alice", rng+"&limit=1").Items[0]
	if it.ID != c.a3 || it.CreatedAt != c.dec1+(2*24+12)*3600*1000 || it.CreatedBy == nil || it.CreatedBy.Username != "alice" ||
		it.UpdatedAt != c.dec1+(9*24+12)*3600*1000 {
		t.Fatalf("row = %+v", it)
	}
	// Without a range: as before, next_cursor null, created_* present.
	rec := c.as("alice", http.MethodGet, "/api/v1/documents/recent", "")
	if body := rec.Body.String(); !strings.Contains(body, `"next_cursor":null`) || !strings.Contains(body, `"created_by":{`) {
		t.Fatalf("body = %s", body)
	}

	for _, q := range []string{
		fmt.Sprintf("from=%d", c.dec1),
		fmt.Sprintf("to=%d", c.jan1),
		fmt.Sprintf("from=%d&to=%d", c.jan1, c.dec1),
		fmt.Sprintf("from=%d&to=%d", c.dec1, c.dec1+367*24*3600*1000),
		rng + "&field=deleted",
		rng + "&cursor=!!",
		rng + "&cursor=" + encodeRecentCursor(5, 0),
		"cursor=" + encodeRecentCursor(5, 1),
		"field=created",
	} {
		wantStatus(t, c.as("alice", http.MethodGet, "/api/v1/documents/recent?"+q, ""), http.StatusBadRequest, CodeBadRequest)
	}
	wantStatus(t, c.as("alice", http.MethodGet, "/api/v1/documents/recent?field=updated", ""), http.StatusOK, "")
	wantStatus(t, c.as("alice", http.MethodGet, "/api/v1/documents/recent?"+rng+fmt.Sprintf("&project_id=%d", c.bravo), ""), http.StatusNotFound, CodeNotFound)

	// A view binding lists the project's notes in the range too.
	c.grantView(t, "alice", c.bravo)
	if got := ids(page("alice", rng)); !reflect.DeepEqual(got, []int64{c.a3, c.a2, c.a5, c.a1, c.b1}) {
		t.Fatalf("with view access: %v", got)
	}
}

func TestNotificationCalendar(t *testing.T) {
	e := newRefsEnv(t)
	at := func(month time.Month, day, hour, minute int) int64 {
		return time.Date(2026, month, day, hour, minute, 0, 0, time.UTC).UnixMilli()
	}
	alpha := e.createProject(t, "alice", "Alpha").ID
	bravo := e.createProject(t, "bob", "Bravo").ID
	a1 := e.createDocument(t, "alice", alpha, "A one", "x").ID
	gone := e.createDocument(t, "alice", alpha, "Gone", "x").ID
	b1 := e.createDocument(t, "bob", bravo, "B one", "x").ID
	wantStatus(t, e.as("alice", http.MethodDelete, fmt.Sprintf("/api/v1/documents/%d", gone), ""), http.StatusNoContent, "")
	alice := e.ids["alice"]
	add := func(doc, created int64, read bool) {
		t.Helper()
		var readAt *int64
		if read {
			readAt = &created
		}
		if _, err := e.db.Writer().ExecContext(t.Context(),
			`INSERT INTO notifications (user_id, kind, document_id, actor_id, created_at, read_at) VALUES (?, 'mention', ?, NULL, ?, ?)`,
			alice, doc, created, readAt); err != nil {
			t.Fatal(err)
		}
	}
	add(a1, at(12, 1, 10, 0), false)
	add(a1, at(12, 1, 23, 30), false)  // Dec 2, 00:30 in Belgrade
	add(a1, at(12, 3, 12, 0), true)    // read
	add(b1, at(12, 4, 12, 0), false)   // bob's private note: not readable
	add(gone, at(12, 5, 12, 0), false) // archived note
	add(a1, at(11, 20, 12, 0), false)  // before the range

	days := func(user, query string) map[string]int {
		t.Helper()
		rec := e.as(user, http.MethodGet, "/api/v1/me/notifications/calendar?"+query, "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[CalendarDays](t, rec).Days
	}
	month := fmt.Sprintf("from=%d&to=%d", at(12, 1, 0, 0), at(12, 31, 0, 0))
	if got, want := days("alice", month), map[string]int{"2026-12-01": 2}; !reflect.DeepEqual(got, want) {
		t.Fatalf("UTC = %v, want %v", got, want)
	}
	if got, want := days("alice", month+"&tz="+url.QueryEscape("Europe/Belgrade")), map[string]int{"2026-12-01": 1, "2026-12-02": 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Belgrade = %v, want %v", got, want)
	}
	if got := days("bob", month); len(got) != 0 {
		t.Fatalf("bob = %v", got)
	}
	// The list narrowed to a range: read ones too, newest first, hidden left out.
	list := func(query string) []int64 {
		t.Helper()
		rec := e.as("alice", http.MethodGet, "/api/v1/me/notifications?"+query, "")
		wantStatus(t, rec, http.StatusOK, "")
		var out []int64
		for _, n := range decodeBody[NotificationPage](t, rec).Items {
			out = append(out, n.CreatedAt)
		}
		return out
	}
	if got, want := list(month), []int64{at(12, 3, 12, 0), at(12, 1, 23, 30), at(12, 1, 10, 0)}; !reflect.DeepEqual(got, want) {
		t.Fatalf("list in range = %v, want %v", got, want)
	}
	if got := list(""); len(got) != 4 {
		t.Fatalf("list without range = %v", got)
	}
	wantStatus(t, e.as("alice", http.MethodGet, fmt.Sprintf("/api/v1/me/notifications?from=%d", at(12, 1, 0, 0)), ""), http.StatusBadRequest, CodeBadRequest)
	// Reading the note's notifications clears its days.
	wantStatus(t, e.as("alice", http.MethodPost, "/api/v1/me/notifications/read", fmt.Sprintf(`{"document_id":%d}`, a1)), http.StatusNoContent, "")
	if got := days("alice", month); len(got) != 0 {
		t.Fatalf("after read = %v", got)
	}
	wantStatus(t, e.as("alice", http.MethodGet, "/api/v1/me/notifications/calendar", ""), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, e.do(http.MethodGet, "/api/v1/me/notifications/calendar?"+month, ""), http.StatusUnauthorized, "")
}

func TestCalendarSummary(t *testing.T) {
	c := newCalendarEnv(t)
	get := func(user, query string) CalendarSummary {
		t.Helper()
		rec := c.as(user, http.MethodGet, "/api/v1/documents/calendar/summary?"+query, "")
		wantStatus(t, rec, http.StatusOK, "")
		return decodeBody[CalendarSummary](t, rec)
	}
	month := fmt.Sprintf("from=%d&to=%d", c.dec1, c.jan1)
	alice, bob := c.ids["alice"], c.ids["bob"]
	tests := []struct {
		name, user, query string
		want              CalendarSummary
	}{
		{"alice: one note created and modified by her counts once", "alice", month, CalendarSummary{
			Created: 4, Modified: 1,
			Projects: []CalendarSummaryCount{{ID: c.alpha, Name: "Alpha", Count: 4}},
			People:   []CalendarSummaryPerson{{ID: alice, Username: "alice", Count: 4}},
		}},
		{"admin sees every project", "admin", month, CalendarSummary{
			Created: 5, Modified: 1,
			Projects: []CalendarSummaryCount{{ID: c.alpha, Name: "Alpha", Count: 4}, {ID: c.bravo, Name: "Bravo", Count: 1}},
			People:   []CalendarSummaryPerson{{ID: alice, Username: "alice", Count: 4}, {ID: bob, Username: "bob", Count: 1}},
		}},
		{"only the modification in range", "alice", fmt.Sprintf("from=%d&to=%d", c.dec1+5*24*3600*1000, c.jan1), CalendarSummary{
			Created: 0, Modified: 1,
			Projects: []CalendarSummaryCount{{ID: c.alpha, Name: "Alpha", Count: 1}},
			People:   []CalendarSummaryPerson{{ID: alice, Username: "alice", Count: 1}},
		}},
		{"project filter", "admin", month + fmt.Sprintf("&project_id=%d", c.bravo), CalendarSummary{
			Created:  1,
			Projects: []CalendarSummaryCount{{ID: c.bravo, Name: "Bravo", Count: 1}},
			People:   []CalendarSummaryPerson{{ID: bob, Username: "bob", Count: 1}},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := get(tt.user, tt.query); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
	wantStatus(t, c.as("alice", http.MethodGet, "/api/v1/documents/calendar/summary", ""), http.StatusBadRequest, CodeBadRequest)
	wantStatus(t, c.as("alice", http.MethodGet, "/api/v1/documents/calendar/summary?"+month+fmt.Sprintf("&project_id=%d", c.bravo), ""), http.StatusNotFound, CodeNotFound)
}
