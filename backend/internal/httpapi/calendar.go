package httpapi

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/notes"
)

// CalendarDays is the answer of GET /api/v1/documents/calendar: the number
// of notes per day ("YYYY-MM-DD" in the asked zone), only days with notes.
// Keep in sync with CalendarDays in frontend/src/lib/api/types.ts.
type CalendarDays struct {
	Days map[string]int `json:"days" doc:"Day (YYYY-MM-DD) → count, only days that have any"`
}

// maxCalendarRange caps the from/to range of the calendar (62 days: a month
// grid of six weeks plus slack).
const maxCalendarRange = 62 * 24 * int64(time.Hour/time.Millisecond)

// GET /api/v1/documents/calendar?from=&to=&field=created|updated|any&tz=&project_id=
// (v7.0.0): how many active notes of the projects the user can view were
// created (default) or last modified on each day of [from, to) (unix ms,
// at most 62 days). Days are calendar days in the IANA zone tz (empty or
// unknown = UTC), bucketed here from the timestamps so no engine needs date
// SQL. project_id narrows it to one project (hidden: 404).
func handleDocumentCalendar(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		from, to, ok := parseRange(w, q.Get("from"), q.Get("to"), maxCalendarRange)
		if !ok {
			return
		}
		field, ok := parseDateField(w, q.Get("field"))
		if !ok {
			return
		}
		projectID, ok := parseViewableProject(w, r, d, q.Get("project_id"))
		if !ok {
			return
		}
		loc := calendarZone(q.Get("tz"))
		u := auth.UserFromContext(r.Context())
		if field == notes.FieldAny || field == notes.FieldModified {
			writeActivityDays(w, r, d, u.ID, u.IsAdmin(), projectID, from, to, loc, field == notes.FieldModified)
			return
		}
		times, err := d.Notes.DocumentTimes(r.Context(), u.ID, u.IsAdmin(), projectID, field, from, to)
		if err != nil {
			internalError(w, r, d, "document calendar", err)
			return
		}
		out := CalendarDays{Days: make(map[string]int)}
		for _, ms := range times {
			out.Days[time.UnixMilli(ms).In(loc).Format(time.DateOnly)]++
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}

// writeActivityDays answers the note calendar for field=any: a note counts
// once on the day it was created and once on the day it was last modified,
// when that day lies in the range (once when both are the same day). With
// modifiedOnly (field=modified) only the day of a change after creation counts.
func writeActivityDays(w http.ResponseWriter, r *http.Request, d Deps, userID int64, admin bool, projectID, from, to int64, loc *time.Location, modifiedOnly bool) {
	rows, err := d.Notes.DocumentActivity(r.Context(), userID, admin, projectID, from, to)
	if err != nil {
		internalError(w, r, d, "document calendar", err)
		return
	}
	out := CalendarDays{Days: make(map[string]int)}
	in := func(ms int64) bool { return ms >= from && ms < to }
	for _, row := range rows {
		if modifiedOnly {
			if in(row.UpdatedAt) && row.UpdatedAt > row.CreatedAt {
				out.Days[time.UnixMilli(row.UpdatedAt).In(loc).Format(time.DateOnly)]++
			}
			continue
		}
		var created string
		if in(row.CreatedAt) {
			created = time.UnixMilli(row.CreatedAt).In(loc).Format(time.DateOnly)
			out.Days[created]++
		}
		if in(row.UpdatedAt) {
			if day := time.UnixMilli(row.UpdatedAt).In(loc).Format(time.DateOnly); day != created {
				out.Days[day]++
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, out)
}

// GET /api/v1/me/notifications/calendar?from=&to=&tz= (v7.0.0): how many of
// the user's unread notifications arrived on each day of [from, to) (unix ms,
// at most 62 days), bucketed in the IANA zone tz like the note calendar, so
// the calendar can mark those days. Only notifications the bell lists count
// (active, readable notes). Same answer shape as the note calendar.
func handleNotificationCalendar(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		from, to, ok := parseRange(w, q.Get("from"), q.Get("to"), maxCalendarRange)
		if !ok {
			return
		}
		loc := calendarZone(q.Get("tz"))
		u := auth.UserFromContext(r.Context())
		times, err := d.Notify.UnreadTimes(r.Context(), u.ID, u.IsAdmin(), from, to)
		if err != nil {
			internalError(w, r, d, "notification calendar", err)
			return
		}
		out := CalendarDays{Days: make(map[string]int)}
		for _, ms := range times {
			out.Days[time.UnixMilli(ms).In(loc).Format(time.DateOnly)]++
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}

// calendarZone loads the IANA zone name; empty, "Local" (the server's zone,
// meaningless to a client) and unknown names are UTC.
func calendarZone(name string) *time.Location {
	if name == "" || name == "Local" {
		return time.UTC
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

// CalendarSummary is the answer of GET /api/v1/documents/calendar/summary.
// Keep in sync with CalendarSummary in frontend/src/lib/api/calendar.ts.
type CalendarSummary struct {
	// Created: notes created in the range; Modified: notes last changed in
	// the range after they were created (a note can count in both).
	Created  int `json:"created" doc:"Documents created in the range"`
	Modified int `json:"modified" doc:"Documents last changed in the range, after they were created"`
	// Unread: the caller's unread notifications that arrived in the range.
	Unread   int                     `json:"unread" doc:"Your unread notifications from the range"`
	Projects []CalendarSummaryCount  `json:"projects" doc:"The most active projects"`
	People   []CalendarSummaryPerson `json:"people" doc:"The most active people"`
}

// CalendarSummaryCount is a project and its number of active notes.
type CalendarSummaryCount struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// CalendarSummaryPerson is a user and how many notes they created or last
// modified in the range.
type CalendarSummaryPerson struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Count    int    `json:"count"`
}

const (
	summaryProjects = 5 // most active projects in the overview
	summaryPeople   = 6 // most active people in the overview
)

// GET /api/v1/documents/calendar/summary?from=&to=&project_id= (v7.0.0): the
// calendar's overview of [from, to) (unix ms, at most 366 days): how many
// notes were created and modified, the caller's unread notifications, and
// the most active projects and people. Same notes as field=any.
func handleCalendarSummary(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		from, to, ok := parseRange(w, q.Get("from"), q.Get("to"), maxRecentRange)
		if !ok {
			return
		}
		projectID, ok := parseViewableProject(w, r, d, q.Get("project_id"))
		if !ok {
			return
		}
		u := auth.UserFromContext(r.Context())
		rows, err := d.Notes.DocumentActivitySummary(r.Context(), u.ID, u.IsAdmin(), projectID, from, to)
		if err != nil {
			internalError(w, r, d, "calendar summary", err)
			return
		}
		out := CalendarSummary{Projects: []CalendarSummaryCount{}, People: []CalendarSummaryPerson{}}
		if d.Notify != nil {
			times, err := d.Notify.UnreadTimes(r.Context(), u.ID, u.IsAdmin(), from, to)
			if err != nil {
				internalError(w, r, d, "calendar summary", err)
				return
			}
			out.Unread = len(times)
		}
		in := func(ms int64) bool { return ms >= from && ms < to }
		projects := map[int64]*CalendarSummaryCount{}
		people := map[int64]*CalendarSummaryPerson{}
		person := func(id *int64, name string) {
			if id == nil {
				return // deleted user
			}
			p := people[*id]
			if p == nil {
				p = &CalendarSummaryPerson{ID: *id, Username: name}
				people[*id] = p
			}
			p.Count++
		}
		for _, row := range rows {
			created := in(row.CreatedAt)
			modified := in(row.UpdatedAt) && row.UpdatedAt > row.CreatedAt
			if created {
				out.Created++
				person(row.CreatedBy, row.CreatedByUsername)
			}
			if modified {
				out.Modified++
				// One note counts once per person.
				if !created || row.CreatedBy == nil || row.UpdatedBy == nil || *row.CreatedBy != *row.UpdatedBy {
					person(row.UpdatedBy, row.UpdatedByUsername)
				}
			}
			if !created && !modified {
				continue // created before the range, touched only by a no-op save
			}
			p := projects[row.ProjectID]
			if p == nil {
				p = &CalendarSummaryCount{ID: row.ProjectID, Name: row.ProjectName}
				projects[row.ProjectID] = p
			}
			p.Count++
		}
		for _, p := range projects {
			out.Projects = append(out.Projects, *p)
		}
		slices.SortFunc(out.Projects, func(a, b CalendarSummaryCount) int {
			return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
		})
		out.Projects = out.Projects[:min(len(out.Projects), summaryProjects)]
		for _, p := range people {
			out.People = append(out.People, *p)
		}
		slices.SortFunc(out.People, func(a, b CalendarSummaryPerson) int {
			return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Username, b.Username), cmp.Compare(a.ID, b.ID))
		})
		out.People = out.People[:min(len(out.People), summaryPeople)]
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, out)
	}
}
