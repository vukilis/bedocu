package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/vukilis/bedocu/internal/apikeys"
	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/auth"
)

// APIKeyResponse is one API key (never the key itself).
// Keep in sync with ApiKey in frontend/src/lib/api/types.ts.
type APIKeyResponse struct {
	ID         int64    `json:"id"`
	Name       string   `json:"name"`
	Prefix     string   `json:"prefix"` // public part: the key starts with bdk_<prefix>_
	Scopes     []string `json:"scopes"`
	ExpiresAt  *int64   `json:"expires_at"` // null = never
	Expired    bool     `json:"expired"`
	CreatedAt  int64    `json:"created_at"`
	LastUsedAt *int64   `json:"last_used_at"` // null = never used
	LastUsedIP string   `json:"last_used_ip"`
}

// APIKeysResponse is GET /api/v1/me/api-keys.
type APIKeysResponse struct {
	Items []APIKeyResponse `json:"items"`
	// Scopes are the resources a new key can be limited to.
	Scopes        []ScopeInfo `json:"scopes"`
	MaxKeys       int         `json:"max_keys"`
	MaxExpiryDays int         `json:"max_expiry_days"`
}

// CreatedAPIKeyResponse is the answer of POST /api/v1/me/api-keys: the only
// time the whole key is shown.
type CreatedAPIKeyResponse struct {
	APIKeyResponse
	Key string `json:"key"`
}

// CreateAPIKeyRequest is the body of POST /api/v1/me/api-keys.
type CreateAPIKeyRequest struct {
	Name      string   `json:"name"`
	Scopes    []string `json:"scopes"`     // "<resource>:read" | "<resource>:write"
	ExpiresAt *int64   `json:"expires_at"` // unix ms, null = never
}

// RenameAPIKeyRequest is the body of PATCH /api/v1/me/api-keys/{id}.
type RenameAPIKeyRequest struct {
	Name string `json:"name"`
}

// registerAPIKeyRoutes: managing keys always needs a browser session, so a
// leaked key can't make itself successors.
func registerAPIKeyRoutes(api *routeTable, d Deps) {
	api.handleFunc("GET /api/v1/me/api-keys", ResMe, Self, handleListAPIKeys(d), sessionOnly())
	api.handleFunc("POST /api/v1/me/api-keys", ResMe, Self, handleCreateAPIKey(d), sessionOnly())
	api.handleFunc("PATCH /api/v1/me/api-keys/{id}", ResMe, Self, handleRenameAPIKey(d), sessionOnly())
	api.handleFunc("DELETE /api/v1/me/api-keys/{id}", ResMe, Self, handleRevokeAPIKey(d), sessionOnly())
	if d.Users != nil {
		api.handle("GET /api/v1/admin/users/{id}/api-keys", ResAdmin, Admin, handleAdminListAPIKeys(d))
		api.handle("DELETE /api/v1/admin/users/{id}/api-keys/{key_id}", ResAdmin, Admin, handleAdminRevokeAPIKey(d))
	}
}

func apiKeyResponse(d Deps, k apikeys.Key) APIKeyResponse {
	return APIKeyResponse{
		ID: k.ID, Name: k.Name, Prefix: k.Prefix, Scopes: k.Scopes, ExpiresAt: k.ExpiresAt,
		Expired:   k.ExpiresAt != nil && *k.ExpiresAt <= d.Auth.Now().UnixMilli(),
		CreatedAt: k.CreatedAt, LastUsedAt: k.LastUsedAt, LastUsedIP: k.LastUsedIP,
	}
}

func apiKeyResponses(d Deps, keys []apikeys.Key) []APIKeyResponse {
	out := make([]APIKeyResponse, len(keys))
	for i, k := range keys {
		out[i] = apiKeyResponse(d, k)
	}
	return out
}

func apiKeyMeta(k apikeys.Key) map[string]any {
	return map[string]any{"name": k.Name, "prefix": k.Prefix, "scopes": k.Scopes.String()}
}

func writeAPIKeyError(w http.ResponseWriter, r *http.Request, d Deps, what string, err error) {
	var inv *apikeys.InvalidError
	switch {
	case errors.Is(err, apikeys.ErrNotFound):
		WriteError(w, http.StatusNotFound, CodeNotFound, "API key not found")
	case errors.Is(err, apikeys.ErrLimit):
		WriteError(w, http.StatusConflict, CodeAPIKeyLimit,
			"you can have at most "+strconv.Itoa(apikeys.MaxPerUser)+" API keys: revoke one first")
	case errors.As(err, &inv):
		WriteError(w, http.StatusBadRequest, CodeBadRequest, inv.Msg)
	default:
		internalError(w, r, d, what, err)
	}
}

// GET /api/v1/me/api-keys
func handleListAPIKeys(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		keys, err := d.APIKeys.List(r.Context(), auth.UserFromContext(r.Context()).ID)
		if err != nil {
			internalError(w, r, d, "list api keys", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, APIKeysResponse{
			Items: apiKeyResponses(d, keys), Scopes: apiKeyScopes,
			MaxKeys: apikeys.MaxPerUser, MaxExpiryDays: apikeys.MaxExpiryDays,
		})
	}
}

// POST /api/v1/me/api-keys
func handleCreateAPIKey(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req CreateAPIKeyRequest
		if !decodeJSON(w, r, 16<<10, &req) {
			return
		}
		for _, s := range req.Scopes {
			if !validScope(s) {
				WriteError(w, http.StatusBadRequest, CodeInvalidScope, "unknown scope "+strconv.Quote(s))
				return
			}
		}
		u := auth.UserFromContext(r.Context())
		k, token, err := d.APIKeys.Create(r.Context(), u.ID, req.Name, auth.ParseScopes(req.Scopes), req.ExpiresAt)
		if err != nil {
			writeAPIKeyError(w, r, d, "create api key", err)
			return
		}
		meta := apiKeyMeta(k)
		if k.ExpiresAt != nil {
			meta["expires_at"] = *k.ExpiresAt
		}
		record(d, r, audit.Entry{
			Category: audit.CatSettings, Action: "api_key_create", TargetType: "api_key", TargetID: audit.ID(k.ID), Meta: meta,
		})
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusCreated, CreatedAPIKeyResponse{APIKeyResponse: apiKeyResponse(d, k), Key: token})
	}
}

// PATCH /api/v1/me/api-keys/{id}
func handleRenameAPIKey(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req RenameAPIKeyRequest
		if !decodeJSON(w, r, 4<<10, &req) {
			return
		}
		old, k, err := d.APIKeys.Rename(r.Context(), auth.UserFromContext(r.Context()).ID, id, req.Name)
		if err != nil {
			writeAPIKeyError(w, r, d, "rename api key", err)
			return
		}
		if old.Name != k.Name {
			record(d, r, audit.Entry{
				Category: audit.CatSettings, Action: "api_key_rename", TargetType: "api_key", TargetID: audit.ID(k.ID),
				Meta: map[string]any{"name": k.Name, "old_name": old.Name, "prefix": k.Prefix},
			})
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, apiKeyResponse(d, k))
	}
}

// DELETE /api/v1/me/api-keys/{id}
func handleRevokeAPIKey(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		k, err := d.APIKeys.Revoke(r.Context(), auth.UserFromContext(r.Context()).ID, id)
		if err != nil {
			writeAPIKeyError(w, r, d, "revoke api key", err)
			return
		}
		record(d, r, audit.Entry{
			Category: audit.CatSettings, Action: "api_key_revoke", TargetType: "api_key", TargetID: audit.ID(k.ID), Meta: apiKeyMeta(k),
		})
		w.WriteHeader(http.StatusNoContent)
	}
}

// GET /api/v1/admin/users/{id}/api-keys
func handleAdminListAPIKeys(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if _, err := d.Users.Get(r.Context(), id); err != nil {
			writeAdminError(w, r, d, "get user", err)
			return
		}
		keys, err := d.APIKeys.List(r.Context(), id)
		if err != nil {
			internalError(w, r, d, "list api keys", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, map[string]any{"items": apiKeyResponses(d, keys)})
	}
}

// DELETE /api/v1/admin/users/{id}/api-keys/{key_id}
func handleAdminRevokeAPIKey(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		keyID, err := strconv.ParseInt(r.PathValue("key_id"), 10, 64)
		if err != nil || keyID <= 0 {
			WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		u, err := d.Users.Get(r.Context(), id)
		if err != nil {
			writeAdminError(w, r, d, "get user", err)
			return
		}
		k, err := d.APIKeys.Revoke(r.Context(), id, keyID)
		if err != nil {
			writeAPIKeyError(w, r, d, "revoke api key", err)
			return
		}
		meta := apiKeyMeta(k)
		meta["username"] = u.Username
		logAdmin(d, r, "user_api_key_revoke", "user", id, meta)
		w.WriteHeader(http.StatusNoContent)
	}
}
