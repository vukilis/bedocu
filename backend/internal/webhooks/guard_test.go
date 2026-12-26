package webhooks

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAllowedIP(t *testing.T) {
	for _, c := range []struct {
		ip              string
		public, private bool // allowed by default, allowed with allow-private
	}{
		{"93.184.216.34", true, true},
		{"8.8.8.8", true, true},
		{"2606:4700:4700::1111", true, true},
		{"127.0.0.1", false, true},
		{"127.8.8.8", false, true},
		{"10.1.2.3", false, true},
		{"172.16.0.1", false, true},
		{"172.31.255.255", false, true},
		{"172.32.0.1", true, true},
		{"192.168.1.1", false, true},
		{"100.64.0.1", false, true},
		{"100.128.0.1", true, true},
		{"198.18.0.1", false, true},
		{"203.0.113.9", false, true},
		{"169.254.169.254", false, false}, // cloud metadata
		{"0.0.0.0", false, false},
		{"0.1.2.3", false, false},
		{"224.0.0.1", false, false},
		{"239.255.255.250", false, false},
		{"255.255.255.255", false, false},
		{"::", false, false},
		{"::1", false, true},
		{"fd00::1", false, true},
		{"fe80::1", false, false},
		{"fe80::1%eth0", false, false},
		{"ff02::1", false, false},
		{"::ffff:10.0.0.1", false, true},
		{"::ffff:169.254.169.254", false, false},
		{"::ffff:8.8.8.8", true, true},
		{"::7f00:1", false, false},           // IPv4-compatible 127.0.0.1
		{"64:ff9b::8.8.8.8", true, true},     // NAT64
		{"64:ff9b::10.0.0.1", false, true},   // NAT64 of a private address
		{"64:ff9b::a9fe:a9fe", false, false}, // NAT64 of 169.254.169.254
		{"64:ff9b:1::a00:1", false, false},   // local-use NAT64
		{"2002:808:808::1", true, true},      // 6to4 of 8.8.8.8
		{"2002:7f00:1::1", false, true},      // 6to4 of 127.0.0.1
		{"2002:a9fe:a9fe::1", false, false},  // 6to4 of 169.254.169.254
		{"2001:0:a00:1::1", false, false},    // Teredo
		{"2001:db8::1", false, false},        // documentation
		{"2a00:1450:4001:80b::200e", true, true},
	} {
		ip := netip.MustParseAddr(c.ip)
		if got := allowedIP(ip, false); got != c.public {
			t.Errorf("allowedIP(%s, false) = %v, want %v", c.ip, got, c.public)
		}
		if got := allowedIP(ip, true); got != c.private {
			t.Errorf("allowedIP(%s, true) = %v, want %v", c.ip, got, c.private)
		}
	}
}

func TestCleanURL(t *testing.T) {
	strict, loose := &Service{}, &Service{opts: Options{AllowPrivate: true}}
	for _, c := range []struct {
		url           string
		strict, loose bool
	}{
		{"https://hooks.example.com/a?token=x", true, true},
		{"https://hooks.example.com:8443/", true, true},
		{"https://8.8.8.8/x", true, true},
		{"http://hooks.example.com/", false, true},
		{"https://localhost/x", false, true},
		{"https://LOCALHOST./x", false, true},
		{"https://app.localhost/x", false, true},
		{"https://127.0.0.1/x", false, true},
		{"https://[::1]:9000/x", false, true},
		{"https://[::ffff:10.0.0.1]/x", false, true},
		{"https://192.168.0.10/x", false, true},
		{"https://169.254.169.254/latest/meta-data", false, false},
		{"https://user:pw@hooks.example.com/", false, false},
		{"https://user@hooks.example.com/", false, false},
		{"https://hooks.example.com/#frag", false, false},
		{"https://hooks.example.com:99999/", false, false},
		{"ftp://hooks.example.com/", false, false},
		{"file:///etc/passwd", false, false},
		{"javascript:alert(1)", false, false},
		{"hooks.example.com/x", false, false},
		{"https:///x", false, false},
		{"", false, false},
		{"https://hooks.example.com/" + strings.Repeat("a", MaxURLLen), false, false},
	} {
		if _, err := strict.cleanURL(c.url); (err == nil) != c.strict {
			t.Errorf("cleanURL(%q) = %v, want ok %v", c.url, err, c.strict)
		} else if inv := (*InvalidError)(nil); err != nil && !errors.As(err, &inv) {
			t.Errorf("cleanURL(%q) = %T, want InvalidError", c.url, err)
		}
		if _, err := loose.cleanURL(c.url); (err == nil) != c.loose {
			t.Errorf("allow private: cleanURL(%q) = %v, want ok %v", c.url, err, c.loose)
		}
	}
}

// fakeDNS answers every A query with ip and everything else with nothing.
func fakeDNS(t *testing.T, ip [4]byte) *net.Resolver {
	t.Helper()
	conn, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			q := buf[:n]
			end := 12
			for q[end] != 0 { // the name's labels
				end += int(q[end]) + 1
			}
			end += 5 // root label, type, class
			ans := append([]byte{q[0], q[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, q[12:end]...)
			if binary.BigEndian.Uint16(q[end-4:]) == 1 {
				ans[7] = 1
				ans = append(ans, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4, ip[0], ip[1], ip[2], ip[3])
			}
			_, _ = conn.WriteTo(ans, from)
		}
	}()
	var d net.Dialer
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return d.DialContext(ctx, "udp", conn.LocalAddr().String())
	}}
}

// TestDialRefusesPrivateNames: a public-looking name that resolves to the
// server's own network is refused when connecting, and no request arrives.
func TestDialRefusesPrivateNames(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	target := "http://hooks.example.com.:" + port + "/x"
	dns := fakeDNS(t, [4]byte{127, 0, 0, 1})

	// The name itself passes the check on saving.
	s := &Service{now: time.Now, client: newClient(false, dns)}
	if _, err := s.cleanURL("https://hooks.example.com.:" + port + "/x"); err != nil {
		t.Fatal(err)
	}
	res := s.post(t.Context(), "https://hooks.example.com.:"+port+"/x", "s", "1-a", "ping", "{}")
	if res.err != errNotAllowed || res.code != nil || hits.Load() != 0 {
		t.Errorf("private address: %+v, %d hits", res, hits.Load())
	}
	// http:// saved while private targets were allowed is refused later on.
	if res = s.post(t.Context(), target, "s", "1-a", "ping", "{}"); res.ok() || hits.Load() != 0 {
		t.Errorf("http:// was sent: %+v", res)
	}
	// The same name goes through when private targets are allowed, so it was
	// the address that was refused.
	s = &Service{now: time.Now, opts: Options{AllowPrivate: true}, client: newClient(true, dns)}
	if res = s.post(t.Context(), target, "s", "1-a", "ping", "{}"); !res.ok() || hits.Load() != 1 {
		t.Errorf("allow private: %+v, %d hits", res, hits.Load())
	}
	// Link-local (cloud metadata) stays out of reach in every mode.
	s.client = newClient(true, fakeDNS(t, [4]byte{169, 254, 169, 254}))
	if res = s.post(t.Context(), target, "s", "1-a", "ping", "{}"); res.err != errNotAllowed {
		t.Errorf("metadata address: %+v", res)
	}
}

func TestPostResults(t *testing.T) {
	var hits atomic.Int64
	inner := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer inner.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, inner.URL, http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/error", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "secret details of the receiver", http.StatusInternalServerError)
	})
	// An endless answer must not keep the sender busy.
	mux.HandleFunc("/endless", func(w http.ResponseWriter, r *http.Request) {
		for r.Context().Err() == nil {
			if _, err := w.Write(make([]byte, 4096)); err != nil {
				return
			}
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	bad := httptest.NewUnstartedServer(mux)
	bad.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused handshake
	bad.StartTLS()
	defer bad.Close()
	closed := httptest.NewServer(mux)
	closed.Close()

	s := &Service{now: time.Now, opts: Options{AllowPrivate: true}, client: newClient(true, nil)}
	for _, c := range []struct {
		url  string
		code int64
		err  string
	}{
		{srv.URL + "/ok", 202, ""},
		{srv.URL + "/redirect", 307, "redirects are not followed"},
		{srv.URL + "/error", 500, "receiver answered with an error"},
		{srv.URL + "/endless", 200, ""},
		{bad.URL + "/ok", 0, "TLS certificate is not valid"},
		{closed.URL + "/ok", 0, "connection refused"},
	} {
		res := s.post(t.Context(), c.url, "s", "1-a", "ping", "{}")
		code := int64(0)
		if res.code != nil {
			code = *res.code
		}
		if code != c.code || res.err != c.err {
			t.Errorf("%s: %d %q, want %d %q", c.url, code, res.err, c.code, c.err)
		}
	}
	if hits.Load() != 0 {
		t.Error("the redirect was followed")
	}
}

// TestProxyOnlyWithAllowPrivate: a proxy would look the host up itself, so
// the environment's proxy counts only when private targets are allowed.
func TestProxyOnlyWithAllowPrivate(t *testing.T) {
	if newClient(false, nil).Transport.(*http.Transport).Proxy != nil {
		t.Error("the proxy from the environment is used by default")
	}
	if newClient(true, nil).Transport.(*http.Transport).Proxy == nil {
		t.Error("no proxy with allow private")
	}
}
