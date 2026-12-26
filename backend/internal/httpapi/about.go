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
	Version   string `json:"version" doc:"Version of bedocu"`
	BuildDate string `json:"build_date" doc:"RFC 3339, or unknown"`
	GoVersion string `json:"go_version" doc:"Go version it was built with"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
}

// appVersion is the stamped version, or "dev" for unstamped builds.
func appVersion(d Deps) string {
	if d.Build.Version == "" {
		return "dev"
	}
	return d.Build.Version
}

func registerAboutRoutes(api *routeTable, d Deps) {
	body := AboutResponse{
		Version: appVersion(d), BuildDate: d.Build.BuildDate,
		GoVersion: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH,
	}
	if body.BuildDate == "" {
		body.BuildDate = "unknown"
	}
	api.handleFunc("GET /api/v1/about", ResMeta, Read, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, body)
	}, doc("Get the version of this instance", returns(AboutResponse{})))
}
