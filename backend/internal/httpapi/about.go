package httpapi

import (
	"net/http"
	"runtime"
)

// BuildInfo describes the running binary. Version and BuildDate are stamped
// with -ldflags at build time (justfile `build`, Dockerfile).
type BuildInfo struct {
	Version   string
	BuildDate string
}

// AboutResponse is GET /api/v1/about.
// Keep in sync with About in frontend/src/lib/api/types.ts.
type AboutResponse struct {
	Version   string `json:"version"`
	BuildDate string `json:"build_date"` // RFC 3339 UTC, or "unknown" for dev builds
	GoVersion string `json:"go_version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
}

func registerAboutRoutes(api *http.ServeMux, d Deps) {
	body := AboutResponse{
		Version: d.Build.Version, BuildDate: d.Build.BuildDate,
		GoVersion: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH,
	}
	if body.Version == "" {
		body.Version = "dev"
	}
	if body.BuildDate == "" {
		body.BuildDate = "unknown"
	}
	api.HandleFunc("GET /api/v1/about", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, body)
	})
}
