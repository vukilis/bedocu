package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/live"
	"github.com/vukilis/bedocu/internal/rbac"
)

// Live event stream errors.
const (
	// CodeTooManyStreams: 429, the user (20) or the process (5000) has too
	// many open event streams.
	CodeTooManyStreams = "too_many_streams"
	// CodeUnavailable: 503, the server is shutting down.
	CodeUnavailable = "unavailable"
)

// HelloEvent is the data of a stream's first frame (event: hello).
// Keep in sync with frontend/src/lib/live.ts.
type HelloEvent struct {
	Epoch       int64  `json:"epoch"`
	Seq         uint64 `json:"seq"`
	HeartbeatMS int64  `json:"heartbeat_ms"`
}

// LiveVisible adapts rbac.Checker.Visible to the hub (project ids).
func LiveVisible(c *rbac.Checker) live.VisibleFunc {
	return func(ctx context.Context, u *auth.User) ([]int64, error) {
		ps, err := c.Visible(ctx, u)
		if err != nil {
			return nil, err
		}
		ids := make([]int64, len(ps))
		for i, p := range ps {
			ids[i] = p.ID
		}
		return ids, nil
	}
}

func registerLiveRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/events", ResEvents, Read, handleEvents(d), sessionOnly())
}

// GET /api/v1/events: the server-sent event stream of the signed-in user
// (v8.0.0 Live events). Frames "id: <epoch>-<seq>", "event: <type>",
// "data: <json>"; the first is "event: hello". Reconnects send
// Last-Event-ID (or ?last_event_id=) and get the missed events replayed, or
// "event: resync". A ": ping" every heartbeat re-checks the session.
func handleEvents(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		last := r.Header.Get("Last-Event-ID")
		if last == "" {
			last = r.URL.Query().Get("last_event_id")
		}
		s, err := d.Live.Open(auth.UserFromContext(ctx), last)
		switch {
		case errors.Is(err, live.ErrTooManyStreams):
			w.Header().Set("Retry-After", "30")
			WriteError(w, http.StatusTooManyRequests, CodeTooManyStreams, "too many open event streams")
			return
		case err != nil:
			w.Header().Set("Retry-After", "5")
			WriteError(w, http.StatusServiceUnavailable, CodeUnavailable, "event stream unavailable")
			return
		}
		defer s.Close()

		// A stream outlives the server's read and write timeouts.
		rc := http.NewResponseController(w)
		_ = rc.SetWriteDeadline(time.Time{})
		_ = rc.SetReadDeadline(time.Time{})
		h := w.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Accel-Buffering", "no") // nginx: don't buffer
		h.Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)

		hub := d.Live
		send := func(it *events.Event) bool {
			ok, err := s.Allow(ctx, it)
			if err != nil {
				d.Logger.ErrorContext(ctx, "live: filter event", "type", string(it.Type), "err", err)
				return true // skip it, keep the stream
			}
			if !ok {
				return true
			}
			if err := live.WriteFrame(w, hub.EventID(it.Seq), string(it.Type), live.ToWire(it)); err != nil {
				return false
			}
			if it.Type == events.AccessChanged && slices.Contains(it.UserIDs, s.User().ID) {
				// The user's own roles or groups changed: re-read them now.
				return recheckSession(ctx, d, r, s)
			}
			return true
		}

		// hello: its id is where the client stands after this frame (the
		// replay's start, or now); without one on resync, so a cut before the
		// resync frame still resyncs on reconnect.
		helloID := hub.EventID(s.Seq)
		switch {
		case s.Resync:
			helloID = ""
		case s.Replay != nil:
			helloID = hub.EventID(s.From)
		}
		hello := HelloEvent{Epoch: hub.Epoch(), Seq: s.Seq, HeartbeatMS: hub.Heartbeat().Milliseconds()}
		if live.WriteFrame(w, helloID, "hello", hello) != nil {
			return
		}
		if s.Resync {
			if live.WriteFrame(w, hub.EventID(s.Seq), "resync", struct{}{}) != nil {
				return
			}
		}
		for _, e := range s.Replay {
			if !send(e) {
				return
			}
		}
		if rc.Flush() != nil {
			return
		}

		ping := time.NewTicker(hub.Heartbeat())
		defer ping.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case it, ok := <-s.C():
				if !ok {
					return // buffer overflow or shutdown: the client reconnects
				}
				if it.Resync {
					if live.WriteFrame(w, "", "resync", struct{}{}) != nil {
						return
					}
				} else if !send(it.Event) {
					return
				}
				if rc.Flush() != nil {
					return
				}
			case <-ping.C:
				if !recheckSession(ctx, d, r, s) {
					return
				}
				if _, err := w.Write([]byte(": ping\n\n")); err != nil {
					return
				}
				if rc.Flush() != nil {
					return
				}
			}
		}
	}
}

// recheckSession re-reads the stream's session: false when it is gone
// (signed out, revoked, expired, account disabled). A changed user (roles)
// replaces the stream's, so its visible set is recomputed.
func recheckSession(ctx context.Context, d Deps, r *http.Request, s *live.Stream) bool {
	if d.Auth == nil {
		return true
	}
	u, err := d.Auth.Authenticate(ctx, auth.SessionToken(r))
	if errors.Is(err, auth.ErrNoSession) {
		return false
	}
	if err != nil {
		d.Logger.WarnContext(ctx, "live: re-check session", "err", err)
		return true
	}
	if u.IsAdmin() != s.User().IsAdmin() || !slices.Equal(u.Roles, s.User().Roles) {
		s.SetUser(u)
	}
	return true
}
