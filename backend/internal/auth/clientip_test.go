package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	trusted, err := ParseTrustedProxies([]string{"10.0.0.0/8", " 172.16.0.1 ", "", "::1"})
	if err != nil {
		t.Fatal(err)
	}
	withProxies := NewIPResolver(trusted)
	noProxies := NewIPResolver(nil)

	tests := []struct {
		name   string
		res    *IPResolver
		remote string
		xff    []string
		realIP string
		want   string
	}{
		{"plain remote", noProxies, "203.0.113.5:1234", nil, "", "203.0.113.5"},
		{"untrusted remote ignores XFF", noProxies, "203.0.113.5:1234", []string{"1.1.1.1"}, "", "203.0.113.5"},
		{"untrusted remote ignores X-Real-IP", withProxies, "203.0.113.5:1234", nil, "1.1.1.1", "203.0.113.5"},
		{"trusted proxy XFF single", withProxies, "10.0.0.2:5555", []string{"198.51.100.7"}, "", "198.51.100.7"},
		{"XFF right-to-left skips trusted", withProxies, "10.0.0.2:5555", []string{"6.6.6.6, 198.51.100.7, 10.1.2.3"}, "", "198.51.100.7"},
		{"XFF multiple headers", withProxies, "10.0.0.2:5555", []string{"6.6.6.6", "198.51.100.7"}, "", "198.51.100.7"},
		{"XFF all trusted returns leftmost", withProxies, "10.0.0.2:5555", []string{"10.9.9.9, 172.16.0.1"}, "", "10.9.9.9"},
		{"XFF garbage stops walk", withProxies, "10.0.0.2:5555", []string{"198.51.100.7, garbage, 10.1.1.1"}, "", "10.1.1.1"},
		{"XFF with port", withProxies, "10.0.0.2:5555", []string{"198.51.100.7:4444"}, "", "198.51.100.7"},
		{"X-Real-IP fallback", withProxies, "10.0.0.2:5555", nil, "198.51.100.9", "198.51.100.9"},
		{"trusted, no headers", withProxies, "10.0.0.2:5555", nil, "", "10.0.0.2"},
		{"ipv6 remote", noProxies, "[2001:db8::1]:443", nil, "", "2001:db8::1"},
		{"ipv6 trusted loopback", withProxies, "[::1]:443", []string{"2001:db8::2"}, "", "2001:db8::2"},
		{"v4-mapped v6", withProxies, "[::ffff:10.0.0.2]:80", []string{"198.51.100.7"}, "", "198.51.100.7"},
		{"bad remote", noProxies, "nonsense", nil, "", "invalid IP"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tt.remote
			for _, v := range tt.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			if tt.realIP != "" {
				r.Header.Set("X-Real-IP", tt.realIP)
			}
			if got := tt.res.ClientIP(r).String(); got != tt.want {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestParseTrustedProxiesError(t *testing.T) {
	for _, in := range []string{"10.0.0.0/33", "not-an-ip"} {
		if _, err := ParseTrustedProxies([]string{in}); err == nil {
			t.Errorf("%q: want error", in)
		}
	}
}
