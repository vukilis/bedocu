package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/webhooks"
)

// Webhooks (v9.0.0, decided 2026-12-25): the users' own ones under
// /api/v1/me/webhooks (always with a browser session, so a leaked API key
// can't set up a lasting copy of the events) and the instance-wide ones
// under /api/v1/admin/webhooks.

// webhookTestsPerMin limits test requests and redeliveries per user.
const webhookTestsPerMin = 20

// WebhookResponse is one webhook, without its secret.
// Keep in sync with Webhook in frontend/src/lib/api/types.ts.
type WebhookResponse struct {
	ID         int64    `json:"id"`
	Name       string   `json:"name"`
	URL        string   `json:"url"`
	EventTypes []string `json:"event_types"`
	// ProjectLimited: it only gets the events of one project. ProjectID is
	// null then when that project was deleted or can't be viewed any more:
	// nothing is sent (problem "project").
	ProjectLimited bool   `json:"project_limited"`
	ProjectID      *int64 `json:"project_id"`
	ProjectName    string `json:"project_name"`
	Enabled        bool   `json:"enabled"`
	// DisabledReason: why bedocu switched it off: "" | "failures" (too many
	// failed deliveries in a row) | "gone" (the receiver answered 410).
	DisabledReason string `json:"disabled_reason"`
	// Problem keeps it from sending: "" | "secret" (the signing secret
	// can't be read: BEDOCU_SECRET_KEY changed or missing) | "project".
	Problem      string `json:"problem"`
	FailureCount int64  `json:"failure_count"` // failed deliveries in a row
	Pending      int64  `json:"pending"`       // deliveries still to be sent
	Retrying     int64  `json:"retrying"`      // those that failed before
	CreatedBy    string `json:"created_by"`    // username; "" = deleted user
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

// WebhooksResponse is GET /api/v1/me/webhooks and /api/v1/admin/webhooks.
type WebhooksResponse struct {
	Items []WebhookResponse `json:"items"`
	// EventTypes are the types a webhook here can subscribe to.
	EventTypes []string `json:"event_types"`
	Max        int      `json:"max"`
	// SecretKeyConfigured: without BEDOCU_SECRET_KEY none can be created.
	SecretKeyConfigured bool `json:"secret_key_configured"`
	// AllowPrivate: http:// and private addresses are allowed.
	AllowPrivate bool `json:"allow_private"`
}

// WebhookSecretResponse is the answer of creating a webhook and of rotating
// its secret: the only times the signing secret is shown.
type WebhookSecretResponse struct {
	WebhookResponse
	Secret string `json:"secret"`
}

// CreateWebhookRequest is the body of POST /api/v1/{me,admin}/webhooks.
type CreateWebhookRequest struct {
	Name       string   `json:"name"`
	URL        string   `json:"url"`
	EventTypes []string `json:"event_types"`
	ProjectID  *int64   `json:"project_id"` // null = every project
	Enabled    *bool    `json:"enabled"`    // absent = true
}

// UpdateWebhookRequest is the body of PATCH /api/v1/{me,admin}/webhooks/{id};
// absent fields stay as they are.
type UpdateWebhookRequest struct {
	Name       *string    `json:"name"`
	URL        *string    `json:"url"`
	EventTypes []string   `json:"event_types"`
	ProjectID  optionalID `json:"project_id"` // null = every project
	Enabled    *bool      `json:"enabled"`
}

// WebhookDeliveryResponse is one entry of a webhook's delivery log.
// Keep in sync with WebhookDelivery in frontend/src/lib/api/types.ts.
type WebhookDeliveryResponse struct {
	ID        int64           `json:"id"`
	Delivery  string          `json:"delivery"` // the X-Bedocu-Delivery header
	EventType string          `json:"event_type"`
	Payload   json.RawMessage `json:"payload"`
	Status    string          `json:"status"` // pending | ok | failed
	Attempts  int64           `json:"attempts"`
	// NextAttemptAt: null when no further attempt is planned.
	NextAttemptAt *int64 `json:"next_attempt_at"`
	StatusCode    *int64 `json:"status_code"` // the receiver's last answer; null = none
	Error         string `json:"error"`
	CreatedAt     int64  `json:"created_at"`
	DeliveredAt   *int64 `json:"delivered_at"`
}

// WebhookDeliveriesResponse is one page of the delivery log, newest first.
type WebhookDeliveriesResponse struct {
	Items       []WebhookDeliveryResponse `json:"items"`
	NextCursor  *string                   `json:"next_cursor"`
	MaxAttempts int                       `json:"max_attempts"`
}

func registerWebhookRoutes(api *routeTable, d Deps) {
	tests := newIPLimiter(webhookTestsPerMin, time.Minute)
	me := webhookHandlers{d: d, tests: tests}
	api.handleFunc("GET /api/v1/me/webhooks", ResMe, Self, me.list, sessionOnly())
	api.handleFunc("POST /api/v1/me/webhooks", ResMe, Self, me.create, sessionOnly())
	api.handleFunc("PATCH /api/v1/me/webhooks/{id}", ResMe, Self, me.update, sessionOnly())
	api.handleFunc("DELETE /api/v1/me/webhooks/{id}", ResMe, Self, me.delete, sessionOnly())
	api.handleFunc("POST /api/v1/me/webhooks/{id}/test", ResMe, Self, me.test, sessionOnly())
	api.handleFunc("POST /api/v1/me/webhooks/{id}/rotate-secret", ResMe, Self, me.rotate, sessionOnly())
	api.handleFunc("GET /api/v1/me/webhooks/{id}/deliveries", ResMe, Self, me.deliveries, sessionOnly())
	api.handleFunc("POST /api/v1/me/webhooks/{id}/deliveries/{delivery_id}/redeliver", ResMe, Self, me.redeliver, sessionOnly())

	all := webhookHandlers{d: d, tests: tests, instance: true}
	api.handleFunc("GET /api/v1/admin/webhooks", ResAdmin, Admin, all.list)
	api.handleFunc("POST /api/v1/admin/webhooks", ResAdmin, Admin, all.create)
	api.handleFunc("PATCH /api/v1/admin/webhooks/{id}", ResAdmin, Admin, all.update)
	api.handleFunc("DELETE /api/v1/admin/webhooks/{id}", ResAdmin, Admin, all.delete)
	api.handleFunc("POST /api/v1/admin/webhooks/{id}/test", ResAdmin, Admin, all.test)
	api.handleFunc("POST /api/v1/admin/webhooks/{id}/rotate-secret", ResAdmin, Admin, all.rotate)
	api.handleFunc("GET /api/v1/admin/webhooks/{id}/deliveries", ResAdmin, Admin, all.deliveries)
	api.handleFunc("POST /api/v1/admin/webhooks/{id}/deliveries/{delivery_id}/redeliver", ResAdmin, Admin, all.redeliver)
}

// webhookHandlers serve the caller's own webhooks or the instance-wide ones.
type webhookHandlers struct {
	d        Deps
	tests    *ipLimiter // test requests and redeliveries, by user
	instance bool
}

// owner is whose webhooks the request is about.
func (h webhookHandlers) owner(r *http.Request) int64 {
	if h.instance {
		return webhooks.Instance
	}
	return auth.UserFromContext(r.Context()).ID
}

// record logs an action on a webhook: its name and the URL's host. The URL
// itself may hold a token, so it is never logged.
func (h webhookHandlers) record(r *http.Request, action string, wh webhooks.Webhook, meta map[string]any) {
	if meta == nil {
		meta = map[string]any{}
	}
	meta["name"], meta["host"] = wh.Name, wh.Host()
	if h.instance {
		logAdmin(h.d, r, action, "webhook", wh.ID, meta)
		return
	}
	record(h.d, r, audit.Entry{
		Category: audit.CatSettings, Action: action, TargetType: "webhook", TargetID: audit.ID(wh.ID), Meta: meta,
	})
}

func (h webhookHandlers) fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	var inv *webhooks.InvalidError
	switch {
	case errors.Is(err, webhooks.ErrNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "webhook not found")
	case errors.Is(err, webhooks.ErrLimit):
		WriteError(w, http.StatusConflict, CodeWebhookLimit,
			"there can be at most "+strconv.Itoa(webhooks.MaxPerOwner)+" webhooks: delete one first")
	case errors.Is(err, webhooks.ErrNoSecretKey):
		WriteError(w, http.StatusConflict, CodeSecretKeyMissing, "BEDOCU_SECRET_KEY is not set, so signing secrets can't be stored")
	case errors.Is(err, webhooks.ErrDisabled):
		WriteError(w, http.StatusConflict, CodeWebhookDisabled, "the webhook is switched off")
	case errors.Is(err, webhooks.ErrInvalidCursor):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, "invalid cursor")
	case errors.As(err, &inv):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, inv.Msg)
	default:
		internalError(w, r, h.d, what, err)
	}
}

// projectName is the name of project id for the caller; ok is false (and
// the answer 404) when the caller can't view it.
func (h webhookHandlers) projectName(w http.ResponseWriter, r *http.Request, id *int64) (name string, ok bool) {
	if id == nil {
		return "", true
	}
	p, ok, err := h.d.RBAC.VisibleOne(r.Context(), auth.UserFromContext(r.Context()), *id)
	if err != nil {
		internalError(w, r, h.d, "webhook project", err)
		return "", false
	}
	if !ok {
		WriteError(w, http.StatusNotFound, CodeNotFound, "project not found")
	}
	return p.Name, ok
}

// response is wh as the caller may see it: a project it is limited to but
// that the caller can't view any more is not named.
func (h webhookHandlers) response(r *http.Request, wh webhooks.Webhook) (WebhookResponse, error) {
	out := WebhookResponse{
		ID: wh.ID, Name: wh.Name, URL: wh.URL, EventTypes: wh.EventTypes,
		ProjectLimited: wh.ProjectLimited, Enabled: wh.Enabled, DisabledReason: wh.DisabledReason, Problem: wh.Problem,
		FailureCount: wh.FailureCount, Pending: wh.Pending, Retrying: wh.Retrying,
		CreatedBy: wh.CreatedByName, CreatedAt: wh.CreatedAt, UpdatedAt: wh.UpdatedAt,
	}
	if wh.ProjectID != nil {
		p, ok, err := h.d.RBAC.VisibleOne(r.Context(), auth.UserFromContext(r.Context()), *wh.ProjectID)
		if err != nil {
			return out, err
		}
		if ok {
			out.ProjectID, out.ProjectName = wh.ProjectID, p.Name
		} else if out.Problem == "" {
			out.Problem = webhooks.ProblemProject
		}
	}
	return out, nil
}

func (h webhookHandlers) write(w http.ResponseWriter, r *http.Request, status int, wh webhooks.Webhook, secret string) {
	resp, err := h.response(r, wh)
	if err != nil {
		internalError(w, r, h.d, "webhook project", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if secret != "" {
		WriteJSON(w, status, WebhookSecretResponse{WebhookResponse: resp, Secret: secret})
		return
	}
	WriteJSON(w, status, resp)
}

func (h webhookHandlers) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.d.Webhooks.List(r.Context(), h.owner(r))
	if err != nil {
		internalError(w, r, h.d, "list webhooks", err)
		return
	}
	out := WebhooksResponse{
		Items: make([]WebhookResponse, len(list)), Max: webhooks.MaxPerOwner,
		SecretKeyConfigured: h.d.Webhooks.KeyConfigured(), AllowPrivate: h.d.Webhooks.AllowPrivate(),
	}
	for i, wh := range list {
		if out.Items[i], err = h.response(r, wh); err != nil {
			internalError(w, r, h.d, "webhook project", err)
			return
		}
	}
	for _, t := range webhooks.OfferedTypes(h.instance) {
		out.EventTypes = append(out.EventTypes, string(t))
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, out)
}

func (h webhookHandlers) create(w http.ResponseWriter, r *http.Request) {
	var req CreateWebhookRequest
	if !decodeJSON(w, r, 16<<10, &req) {
		return
	}
	project, ok := h.projectName(w, r, req.ProjectID)
	if !ok {
		return
	}
	wh, secret, err := h.d.Webhooks.Create(r.Context(), h.owner(r), auth.UserFromContext(r.Context()).ID, webhooks.Input{
		Name: req.Name, URL: req.URL, EventTypes: req.EventTypes, ProjectID: req.ProjectID,
		Enabled: req.Enabled == nil || *req.Enabled,
	})
	if err != nil {
		h.fail(w, r, "create webhook", err)
		return
	}
	wh.CreatedByName = auth.UserFromContext(r.Context()).Username
	meta := map[string]any{"events": strings.Join(wh.EventTypes, " ")}
	if project != "" {
		meta["project"], meta["project_id"] = project, *req.ProjectID
	}
	h.record(r, "webhook_create", wh, meta)
	h.write(w, r, http.StatusCreated, wh, secret)
}

func (h webhookHandlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req UpdateWebhookRequest
	if !decodeJSON(w, r, 16<<10, &req) {
		return
	}
	p := webhooks.Patch{Name: req.Name, URL: req.URL, EventTypes: req.EventTypes, Enabled: req.Enabled}
	project := ""
	if req.ProjectID.Set {
		if project, ok = h.projectName(w, r, req.ProjectID.Value); !ok {
			return
		}
		p.Project = &webhooks.ProjectLimit{ID: req.ProjectID.Value}
	}
	before, after, err := h.d.Webhooks.Update(r.Context(), h.owner(r), id, p)
	if err != nil {
		h.fail(w, r, "update webhook", err)
		return
	}
	if meta := webhookChanges(before, after, project); meta != nil {
		h.record(r, "webhook_update", after, meta)
	}
	h.write(w, r, http.StatusOK, after, "")
}

// webhookChanges is the log entry's meta for an update; nil = nothing changed.
func webhookChanges(before, after webhooks.Webhook, project string) map[string]any {
	meta := map[string]any{}
	var changed []string
	if before.Name != after.Name {
		changed = append(changed, "name")
		meta["old_name"] = before.Name
	}
	if before.URL != after.URL {
		changed = append(changed, "url")
		if before.Host() != after.Host() {
			meta["old_host"] = before.Host()
		}
	}
	if !slices.Equal(before.EventTypes, after.EventTypes) {
		changed = append(changed, "event_types")
		meta["events"] = strings.Join(after.EventTypes, " ")
	}
	sameProject := before.ProjectLimited == after.ProjectLimited &&
		(before.ProjectID == nil) == (after.ProjectID == nil) && (before.ProjectID == nil || *before.ProjectID == *after.ProjectID)
	if !sameProject {
		changed = append(changed, "project")
		if after.ProjectID != nil {
			meta["project"], meta["project_id"] = project, *after.ProjectID
		}
	}
	if before.Enabled != after.Enabled {
		changed = append(changed, "enabled")
		meta["enabled"] = after.Enabled
	}
	if changed == nil {
		return nil
	}
	meta["changed"] = strings.Join(changed, ", ")
	return meta
}

func (h webhookHandlers) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	wh, err := h.d.Webhooks.Delete(r.Context(), h.owner(r), id)
	if err != nil {
		h.fail(w, r, "delete webhook", err)
		return
	}
	h.record(r, "webhook_delete", wh, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (h webhookHandlers) rotate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	wh, secret, err := h.d.Webhooks.RotateSecret(r.Context(), h.owner(r), id)
	if err != nil {
		h.fail(w, r, "rotate webhook secret", err)
		return
	}
	h.record(r, "webhook_secret_rotate", wh, nil)
	h.write(w, r, http.StatusOK, wh, secret)
}

// limited answers 429 when the caller sent too many requests by hand.
func (h webhookHandlers) limited(w http.ResponseWriter, r *http.Request) bool {
	ok, retry := h.tests.allow(strconv.FormatInt(auth.UserFromContext(r.Context()).ID, 10))
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())))
		WriteError(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many webhook tests, try again later")
	}
	return !ok
}

func webhookDelivery(x webhooks.Delivery) WebhookDeliveryResponse {
	return WebhookDeliveryResponse{
		ID: x.ID, Delivery: x.Key, EventType: x.EventType, Payload: json.RawMessage(x.Payload), Status: x.Status,
		Attempts: x.Attempts, NextAttemptAt: x.NextAttemptAt, StatusCode: x.StatusCode, Error: x.Error,
		CreatedAt: x.CreatedAt, DeliveredAt: x.DeliveredAt,
	}
}

// test sends a ping at once and answers with its result.
func (h webhookHandlers) test(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || h.limited(w, r) {
		return
	}
	wh, res, err := h.d.Webhooks.Test(r.Context(), h.owner(r), id)
	if err != nil {
		h.fail(w, r, "test webhook", err)
		return
	}
	meta := map[string]any{"ok": res.Status == webhooks.StatusOK}
	if res.StatusCode != nil {
		meta["status_code"] = *res.StatusCode
	}
	h.record(r, "webhook_test", wh, meta)
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, webhookDelivery(res))
}

func (h webhookHandlers) deliveries(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	limit, ok := parseLimit(w, r.URL.Query().Get("limit"))
	if !ok {
		return
	}
	list, next, err := h.d.Webhooks.Deliveries(r.Context(), h.owner(r), id, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		h.fail(w, r, "list webhook deliveries", err)
		return
	}
	out := WebhookDeliveriesResponse{Items: make([]WebhookDeliveryResponse, len(list)), MaxAttempts: webhooks.MaxAttempts}
	for i, x := range list {
		out.Items[i] = webhookDelivery(x)
	}
	if next != "" {
		out.NextCursor = &next
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, out)
}

func (h webhookHandlers) redeliver(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	deliveryID, err := strconv.ParseInt(r.PathValue("delivery_id"), 10, 64)
	if err != nil || deliveryID <= 0 {
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		return
	}
	if h.limited(w, r) {
		return
	}
	wh, res, err := h.d.Webhooks.Redeliver(r.Context(), h.owner(r), id, deliveryID)
	if err != nil {
		h.fail(w, r, "redeliver webhook", err)
		return
	}
	h.record(r, "webhook_redeliver", wh, map[string]any{"event": res.EventType, "delivery": res.Key})
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, webhookDelivery(res))
}
