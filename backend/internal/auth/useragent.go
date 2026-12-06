package auth

import "strings"

// UserAgentInfo is the parsed OS and browser of a User-Agent header.
type UserAgentInfo struct {
	OS      string
	Browser string
}

const unknown = "Unknown"

// ParseUserAgent extracts a human-readable OS and browser from a User-Agent
// string. It is intentionally small: it covers the major platforms and
// browsers and returns "Unknown" for anything else. Brave and other Chromium
// forks that don't brand their UA are reported as Chrome.
func ParseUserAgent(ua string) UserAgentInfo {
	return UserAgentInfo{OS: parseOS(ua), Browser: parseBrowser(ua)}
}

func parseOS(ua string) string {
	switch {
	case strings.Contains(ua, "iPad"):
		if v := versionAfter(ua, "CPU OS "); v != "" {
			return "iPadOS " + v
		}
		return "iPadOS"
	case strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPod"):
		if v := versionAfter(ua, "iPhone OS "); v != "" {
			return "iOS " + v
		}
		return "iOS"
	case strings.Contains(ua, "Windows NT "):
		switch versionAfter(ua, "Windows NT ") {
		case "10.0":
			return "Windows 10/11"
		case "6.3":
			return "Windows 8.1"
		case "6.2":
			return "Windows 8"
		case "6.1":
			return "Windows 7"
		}
		return "Windows"
	case strings.Contains(ua, "Windows"):
		return "Windows"
	case strings.Contains(ua, "CrOS"):
		return "ChromeOS"
	case strings.Contains(ua, "Android"):
		if v := versionAfter(ua, "Android "); v != "" {
			return "Android " + v
		}
		return "Android"
	case strings.Contains(ua, "Macintosh") || strings.Contains(ua, "Mac OS X"):
		// Browsers freeze the macOS version at 10.15.7, so don't report it.
		return "macOS"
	case strings.Contains(ua, "Linux") || strings.Contains(ua, "X11"):
		return "Linux"
	}
	return unknown
}

func parseBrowser(ua string) string {
	// Order matters: Chromium forks also contain "Chrome/" and "Safari/".
	for _, b := range []struct{ token, name string }{
		{"EdgiOS/", "Edge"},
		{"EdgA/", "Edge"},
		{"Edg/", "Edge"},
		{"Edge/", "Edge"},
		{"OPR/", "Opera"},
		{"OPiOS/", "Opera"},
		{"SamsungBrowser/", "Samsung Internet"},
		{"FxiOS/", "Firefox"},
		{"Firefox/", "Firefox"},
		{"CriOS/", "Chrome"},
		{"Chrome/", "Chrome"},
	} {
		if strings.Contains(ua, b.token) {
			return withMajor(b.name, versionAfter(ua, b.token))
		}
	}
	if strings.Contains(ua, "Opera") {
		return "Opera"
	}
	if strings.Contains(ua, "Safari/") && strings.Contains(ua, "Version/") {
		return withMajor("Safari", versionAfter(ua, "Version/"))
	}
	return unknown
}

// versionAfter returns the dotted version following prefix in s, with '_'
// normalized to '.', or "".
func versionAfter(s, prefix string) string {
	i := strings.Index(s, prefix)
	if i < 0 {
		return ""
	}
	s = s[i+len(prefix):]
	end := 0
	for end < len(s) {
		c := s[end]
		if (c >= '0' && c <= '9') || c == '.' || c == '_' {
			end++
			continue
		}
		break
	}
	return strings.Trim(strings.ReplaceAll(s[:end], "_", "."), ".")
}

// withMajor appends the major version (Safari keeps major.minor).
func withMajor(name, v string) string {
	if v == "" {
		return name
	}
	parts := strings.Split(v, ".")
	if name == "Safari" && len(parts) > 1 {
		return name + " " + parts[0] + "." + parts[1]
	}
	return name + " " + parts[0]
}
