package auth

import (
	"encoding/json"
	"net/http"
)

// writeError writes the API error shape {"error":{"code":..,"message":..}}.
// It mirrors httpapi.WriteError; auth cannot import httpapi (httpapi imports auth).
func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
