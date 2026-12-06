package auth

import (
	"net/netip"
	"path/filepath"
	"testing"
)

func TestParseUserAgent(t *testing.T) {
	tests := []struct {
		name, ua, os, browser string
	}{
		{"Chrome Windows",
			"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36",
			"Windows 10/11", "Chrome 124"},
		{"Edge Windows",
			"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36 Edg/124.0.2478.51",
			"Windows 10/11", "Edge 124"},
		{"Firefox Windows 7",
			"Mozilla/5.0 (Windows NT 6.1; Win64; x64; rv:115.0) Gecko/20100101 Firefox/115.0",
			"Windows 7", "Firefox 115"},
		{"Safari macOS",
			"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4.1 Safari/605.1.15",
			"macOS", "Safari 17.4"},
		{"Firefox macOS",
			"Mozilla/5.0 (Macintosh; Intel Mac OS X 14.4; rv:125.0) Gecko/20100101 Firefox/125.0",
			"macOS", "Firefox 125"},
		{"Opera Windows",
			"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/123.0.0.0 Safari/537.36 OPR/109.0.0.0",
			"Windows 10/11", "Opera 109"},
		{"Brave Linux (reports as Chrome)",
			"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36",
			"Linux", "Chrome 124"},
		{"Firefox Linux",
			"Mozilla/5.0 (X11; Ubuntu; Linux x86_64; rv:126.0) Gecko/20100101 Firefox/126.0",
			"Linux", "Firefox 126"},
		{"Safari iPhone",
			"Mozilla/5.0 (iPhone; CPU iPhone OS 17_4_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4.1 Mobile/15E148 Safari/604.1",
			"iOS 17.4.1", "Safari 17.4"},
		{"Chrome iPhone",
			"Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/124.0.6367.71 Mobile/15E148 Safari/604.1",
			"iOS 17.4", "Chrome 124"},
		{"Firefox iPhone",
			"Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) FxiOS/125.0 Mobile/15E148 Safari/605.1.15",
			"iOS 17.4", "Firefox 125"},
		{"Edge iPhone",
			"Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 EdgiOS/124.0.2478.50 Mobile/15E148 Safari/605.1.15",
			"iOS 17.4", "Edge 124"},
		{"Safari iPad",
			"Mozilla/5.0 (iPad; CPU OS 16_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/16.6 Mobile/15E148 Safari/604.1",
			"iPadOS 16.6", "Safari 16.6"},
		{"Chrome Android",
			"Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Mobile Safari/537.36",
			"Android 10", "Chrome 124"},
		{"Firefox Android",
			"Mozilla/5.0 (Android 14; Mobile; rv:125.0) Gecko/125.0 Firefox/125.0",
			"Android 14", "Firefox 125"},
		{"Samsung Internet",
			"Mozilla/5.0 (Linux; Android 13; SM-S911B) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/24.0 Chrome/117.0.0.0 Mobile Safari/537.36",
			"Android 13", "Samsung Internet 24"},
		{"Edge Android",
			"Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Mobile Safari/537.36 EdgA/124.0.2478.64",
			"Android 10", "Edge 124"},
		{"ChromeOS",
			"Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36",
			"ChromeOS", "Chrome 124"},
		{"curl", "curl/8.7.1", "Unknown", "Unknown"},
		{"empty", "", "Unknown", "Unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseUserAgent(tt.ua)
			if got.OS != tt.os || got.Browser != tt.browser {
				t.Fatalf("got %+v, want {%s %s}", got, tt.os, tt.browser)
			}
		})
	}
}

func TestGeo(t *testing.T) {
	if got := (NoGeo{}).Locate(netip.MustParseAddr("8.8.8.8")); got != UnknownLocation {
		t.Fatalf("NoGeo: %q", got)
	}
	if _, err := OpenGeoIP(filepath.Join(t.TempDir(), "missing.mmdb")); err == nil {
		t.Fatal("OpenGeoIP on missing file: want error")
	}
	tests := []struct{ city, country, want string }{
		{"Belgrade", "Serbia", "Belgrade, Serbia"},
		{"", "Serbia", "Serbia"},
		{"Belgrade", "", "Belgrade"},
		{"", "", UnknownLocation},
	}
	for _, tt := range tests {
		if got := formatLocation(tt.city, tt.country); got != tt.want {
			t.Errorf("formatLocation(%q,%q) = %q, want %q", tt.city, tt.country, got, tt.want)
		}
	}
}
