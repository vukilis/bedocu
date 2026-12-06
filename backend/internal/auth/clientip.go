package auth

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// IPResolver determines the real client IP. Forwarding headers are honored
// only when the direct peer (RemoteAddr) is a trusted proxy.
type IPResolver struct {
	trusted []netip.Prefix
}

// NewIPResolver returns a resolver that trusts the given proxy prefixes.
func NewIPResolver(trusted []netip.Prefix) *IPResolver {
	return &IPResolver{trusted: trusted}
}

func (res *IPResolver) isTrusted(a netip.Addr) bool {
	for _, p := range res.trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// ClientIP returns the client address. If RemoteAddr is a trusted proxy, it
// walks X-Forwarded-For right to left, skipping trusted hops, and returns the
// first untrusted address; then falls back to X-Real-IP; else RemoteAddr.
// The zero Addr is returned if nothing parses.
func (res *IPResolver) ClientIP(r *http.Request) netip.Addr {
	remote := parseRemoteAddr(r.RemoteAddr)
	if !remote.IsValid() || !res.isTrusted(remote) {
		return remote
	}
	if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
		hops := strings.Split(strings.Join(xff, ","), ",")
		var leftmost netip.Addr
		for i := len(hops) - 1; i >= 0; i-- {
			a := parseHop(hops[i])
			if !a.IsValid() {
				// Garbage in the chain: everything left of it is client-controlled.
				break
			}
			leftmost = a
			if !res.isTrusted(a) {
				return a
			}
		}
		if leftmost.IsValid() {
			return leftmost // every hop was a trusted proxy
		}
	}
	if a := parseHop(r.Header.Get("X-Real-IP")); a.IsValid() {
		return a
	}
	return remote
}

func parseRemoteAddr(s string) netip.Addr {
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap()
	}
	host, _, err := net.SplitHostPort(s)
	if err != nil {
		host = s
	}
	return parseHop(host)
}

func parseHop(s string) netip.Addr {
	s = strings.TrimSpace(s)
	if s == "" {
		return netip.Addr{}
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap()
	}
	s = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap().WithZone("")
}
