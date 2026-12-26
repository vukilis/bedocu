package httpapi

import (
	"net/http"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/locks"
	"github.com/vukilis/bedocu/internal/rbac"
)

// LockTokenHeader carries the editor's lock token on saves and lock release.
const LockTokenHeader = "X-Lock-Token" //nolint:gosec // header name, not a credential

// LockInfo describes who holds a document's edit lock. Timestamps are unix
// ms. The token is never sent. Keep in sync with LockInfo in
// frontend/src/lib/api/types.ts.
type LockInfo struct {
	User      UserRef `json:"user"`
	Since     int64   `json:"since"`
	ExpiresAt int64   `json:"expires_at"`
}

// LockResponse is the body of GET/PUT /documents/{id}/lock; lock is null
// when nobody is editing.
type LockResponse struct {
	Lock *LockInfo `json:"lock" doc:"null = nobody is editing"`
}

// LockedBody is the 423 body of a lock or save refused because another
// editor holds the lock.
type LockedBody struct {
	Error ErrorDetail `json:"error"`
	Lock  LockInfo    `json:"lock"`
}

// AcquireLockRequest is the body of PUT /documents/{id}/lock.
type AcquireLockRequest struct {
	Token string `json:"token" doc:"Your own random token, 16 to 64 characters of A-Z, a-z, 0-9, _ and -" api:"required"`
	Force bool   `json:"force" doc:"Take the lock over from someone else"`
}

func lockInfo(l locks.Lock) LockInfo {
	return LockInfo{
		User:  UserRef{ID: l.UserID, Username: l.Username},
		Since: l.Since.UnixMilli(), ExpiresAt: l.Expires.UnixMilli(),
	}
}

func writeLocked(w http.ResponseWriter, l locks.Lock) {
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusLocked, LockedBody{
		Error: ErrorDetail{Code: CodeDocumentLocked, Message: l.Username + " is editing this note"},
		Lock:  lockInfo(l),
	})
}

// lockOwner is the editor a request comes from: the session's user and the
// X-Lock-Token header ("" for requests that come from no editor).
func lockOwner(r *http.Request) locks.Owner {
	u := auth.UserFromContext(r.Context())
	return locks.Owner{Token: r.Header.Get(LockTokenHeader), UserID: u.ID, Username: u.Username}
}

// checkLock refuses (423) a change to document id while another editor
// holds its lock (see locks.Manager.Check). Call it after the RBAC check.
func checkLock(w http.ResponseWriter, r *http.Request, d Deps, id int64) bool {
	if d.Locks == nil {
		return true
	}
	if l, ok := d.Locks.Check(id, lockOwner(r)); !ok {
		writeLocked(w, l)
		return false
	}
	return true
}

func registerLockRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/documents/{id}/lock", ResDocuments, Read, handleGetLock(d),
		doc("See who is editing a document", returns(LockResponse{})))
	api.handleFunc("PUT /api/v1/documents/{id}/lock", ResDocuments, Write, handleAcquireLock(d),
		doc("Take or renew the edit lock of a document", takes(AcquireLockRequest{}), returns(LockResponse{}), fails(CodeDocumentLocked),
			detail("While you hold the lock nobody else can save the document. It lapses after 2 minutes, so renew it every 30 seconds with the same token, and send the token as `X-Lock-Token` when you save. A single save needs no lock.")))
	api.handleFunc("DELETE /api/v1/documents/{id}/lock", ResDocuments, Write, handleReleaseLock(d),
		doc("Release the edit lock of a document", returnsNothing(),
			param(paramDoc{In: "header", Name: LockTokenHeader, Type: "string", Text: "The token the lock was taken with; without it nothing happens"})))
}

// GET /api/v1/documents/{id}/lock: who is editing the note (view access).
func handleGetLock(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _, ok := authorizeDocument(w, r, d, rbac.View)
		if !ok {
			return
		}
		var resp LockResponse
		if l, held := d.Locks.Get(id); held {
			info := lockInfo(l)
			resp.Lock = &info
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, resp)
	}
}

// PUT /api/v1/documents/{id}/lock {token, force}: takes or renews the edit
// lock (write access). The editor calls it when it opens and then as a
// heartbeat. Another editor's lock answers 423 with its holder, unless force
// takes it over (audit-logged as document/lock_takeover).
func handleAcquireLock(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, meta, ok := authorizeDocument(w, r, d, rbac.Write)
		if !ok {
			return
		}
		var req AcquireLockRequest
		if !decodeJSON(w, r, 1<<10, &req) {
			return
		}
		if !locks.ValidToken(req.Token) {
			WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid lock token")
			return
		}
		o := lockOwner(r)
		o.Token = req.Token
		l, prev, out := d.Locks.Acquire(id, o, req.Force)
		if out == locks.Refused {
			writeLocked(w, l)
			return
		}
		if out != locks.Renewed {
			emit(d, r, events.Event{
				Type: events.LockAcquired, ProjectID: meta.ProjectID, CollectionID: idOf(meta.CollectionID), DocumentID: id,
				Meta: map[string]any{"takeover": out == locks.TakenOver},
			})
		}
		if prev != nil {
			record(d, r, audit.Entry{
				Category: audit.CatDocument, Action: "lock_takeover", TargetType: "document", TargetID: audit.ID(id),
				Meta: map[string]any{"title": meta.Title, "from": prev.Username},
			})
		}
		info := lockInfo(l)
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, LockResponse{Lock: &info})
	}
}

// DELETE /api/v1/documents/{id}/lock with X-Lock-Token: releases the lock if
// this editor holds it (the editor closed). Always 204: only the holder's
// own token can release, so it needs no permission check.
func handleReleaseLock(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if o := lockOwner(r); o.Token != "" && d.Locks.Release(id, o) {
			emit(d, r, documentEvent(d, r, events.LockReleased, id))
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
