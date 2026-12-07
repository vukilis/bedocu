package httpapi

import (
	"net/http"
	"net/http/pprof"

	"github.com/vukilis/bedocu/internal/auth"
)

// pprofPrefix is where the profiles are mounted. pprof.Index only resolves
// paths under /debug/pprof/, so the API prefix in front of it is stripped.
const pprofPrefix = "/api/v1/admin/debug/pprof/"

// registerPprofRoutes exposes net/http/pprof to admins when BEDOCU_PPROF is
// on. The handlers are mounted explicitly (never http.DefaultServeMux), so
// importing net/http/pprof publishes nothing by itself. Example:
//
//	curl -b 'bedocu_session=...' http://localhost:8080/api/v1/admin/debug/pprof/profile?seconds=30 > cpu.out
func registerPprofRoutes(api *http.ServeMux) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /debug/pprof/", pprof.Index) // index and named profiles (heap, goroutine, ...)
	mux.HandleFunc("GET /debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
	api.Handle(pprofPrefix, auth.RequireAdmin(http.StripPrefix("/api/v1/admin", mux)))
}
