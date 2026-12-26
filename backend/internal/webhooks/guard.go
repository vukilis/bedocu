package webhooks

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// maxAnswerBytes is how much of an answer's body is read (and thrown away)
// so the connection can be used again.
const maxAnswerBytes = 64 << 10

// errBlocked: the URL's host resolved to an address webhooks may not reach.
var errBlocked = errors.New("address not allowed")

// What the delivery log says about a failed attempt. Never the address or
// the URL: a user must not learn what a name resolves to inside the
// server's network.
const (
	errSwitchedOff  = "webhook was switched off"
	errNoSecret     = "signing secret can't be read"
	errOwnerBlocked = "the owner's account can't receive events"
	errNotAllowed   = "address not allowed (private or reserved network)"
)

// cleanURL checks a webhook's URL and returns it as it will be requested.
// Names are only resolved when a request is sent (see checkDial); addresses
// written into the URL are refused right away.
func (s *Service) cleanURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	switch {
	case raw == "":
		return "", &InvalidError{Msg: "URL is required"}
	case len(raw) > MaxURLLen:
		return "", &InvalidError{Msg: fmt.Sprintf("URL must be at most %d characters", MaxURLLen)}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Opaque != "" {
		return "", &InvalidError{Msg: "URL is not valid"}
	}
	switch {
	case u.Scheme != "https" && (u.Scheme != "http" || !s.opts.AllowPrivate):
		return "", &InvalidError{Msg: "URL must start with https://"}
	case u.User != nil:
		return "", &InvalidError{Msg: "URL must not contain a user name or password"}
	case u.Fragment != "" || strings.Contains(raw, "#"):
		return "", &InvalidError{Msg: "URL must not contain a # part"}
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return "", &InvalidError{Msg: "URL has an invalid port"}
		}
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		if !allowedIP(ip, s.opts.AllowPrivate) {
			return "", &InvalidError{Msg: "URL points to a private or reserved address"}
		}
	} else if !s.opts.AllowPrivate && (host == "localhost" || strings.HasSuffix(host, ".localhost")) {
		return "", &InvalidError{Msg: "URL points to a private or reserved address"}
	}
	out := u.String()
	if len(out) > MaxURLLen { // escaping made it longer
		return "", &InvalidError{Msg: fmt.Sprintf("URL must be at most %d characters", MaxURLLen)}
	}
	return out, nil
}

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, p := range list {
		out[i] = netip.MustParsePrefix(p)
	}
	return out
}

var (
	// neverV4 is refused in every mode: link-local (cloud metadata at
	// 169.254.169.254 included), "this" network, multicast and reserved.
	neverV4 = prefixes("0.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4", "240.0.0.0/4")
	// privateV4 is what BEDOCU_WEBHOOK_ALLOW_PRIVATE opens.
	privateV4 = prefixes("10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16",
		"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24")
	privateV6 = prefixes("::1/128", "fc00::/7")

	publicV6 = netip.MustParsePrefix("2000::/3")
	// neverV6 are the parts of 2000::/3 that aren't ordinary hosts: protocol
	// assignments (Teredo included) and documentation.
	neverV6 = prefixes("2001::/23", "2001:db8::/32", "3fff::/20")
	nat64   = netip.MustParsePrefix("64:ff9b::/96")
	sixTo4  = netip.MustParsePrefix("2002::/16")
)

func inAny(ip netip.Addr, list []netip.Prefix) bool {
	for _, p := range list {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// allowedIP reports whether a webhook may connect to ip. IPv6 is an allow
// list (global unicast), IPv4 a block list. An IPv4 address inside an IPv6
// one (mapped, NAT64, 6to4) is judged as that IPv4 address.
func allowedIP(ip netip.Addr, allowPrivate bool) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.Zone() != "" {
		return false
	}
	if ip.Is4() {
		return !inAny(ip, neverV4) && (allowPrivate || !inAny(ip, privateV4))
	}
	b := ip.As16()
	switch {
	case nat64.Contains(ip):
		return allowedIP(netip.AddrFrom4([4]byte(b[12:16])), allowPrivate)
	case sixTo4.Contains(ip):
		return allowedIP(netip.AddrFrom4([4]byte(b[2:6])), allowPrivate)
	case inAny(ip, privateV6):
		return allowPrivate
	}
	return publicV6.Contains(ip) && !inAny(ip, neverV6)
}

// checkDial is a net.Dialer.Control: it sees the address the socket is about
// to connect to, after the DNS lookup, so a name that resolves to a private
// address (also only the second time, "DNS rebinding") doesn't get through.
func checkDial(allowPrivate bool) func(network, address string, _ syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !allowedIP(ap.Addr(), allowPrivate) {
			return errBlocked
		}
		return nil
	}
}

// newClient is the HTTP client deliveries go out with. It follows no
// redirects. HTTP_PROXY/HTTPS_PROXY count only with allowPrivate: a proxy
// looks the host up itself, so checkDial would only ever see the proxy.
// resolver nil = the system's (tests bring their own).
func newClient(allowPrivate bool, resolver *net.Resolver) *http.Client {
	dialer := &net.Dialer{Timeout: Timeout, KeepAlive: 30 * time.Second, Resolver: resolver, Control: checkDial(allowPrivate)}
	t := &http.Transport{
		DialContext:            dialer.DialContext,
		ForceAttemptHTTP2:      true,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:    Timeout,
		MaxIdleConns:           maxInFlight,
		MaxIdleConnsPerHost:    2,
		IdleConnTimeout:        30 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		DisableCompression:     true,
	}
	if allowPrivate {
		t.Proxy = http.ProxyFromEnvironment
	}
	return &http.Client{
		Transport:     t,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// attempt is the result of one request.
type attempt struct {
	code *int64 // the receiver's status; nil = no answer
	err  string // short text for the log; "" = delivered
}

func (a attempt) ok() bool   { return a.err == "" }
func (a attempt) gone() bool { return a.code != nil && *a.code == http.StatusGone }

// post sends one signed request. Every attempt has its own timestamp, so a
// receiver may refuse old ones.
func (s *Service) post(ctx context.Context, target, secret, key, typ, body string) attempt {
	// Checked again: the row may come from a time when private targets were
	// allowed.
	target, err := s.cleanURL(target)
	if err != nil {
		return attempt{err: err.Error()}
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(body))
	if err != nil {
		return attempt{err: "URL is not valid"}
	}
	ts := strconv.FormatInt(s.now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", s.agent)
	req.Header.Set("X-Bedocu-Event", typ)
	req.Header.Set("X-Bedocu-Delivery", key)
	req.Header.Set("X-Bedocu-Timestamp", ts)
	req.Header.Set("X-Bedocu-Signature", Sign(secret, ts, body))
	resp, err := s.client.Do(req)
	if err != nil {
		return attempt{err: describe(err)}
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.CopyN(io.Discard, resp.Body, maxAnswerBytes)
	code := int64(resp.StatusCode)
	switch {
	case code >= 200 && code <= 299:
		return attempt{code: &code}
	case code >= 300 && code <= 399:
		return attempt{code: &code, err: "redirects are not followed"}
	}
	return attempt{code: &code, err: "receiver answered with an error"}
}

// describe turns a request error into a short text without addresses.
func describe(err error) string {
	var (
		dns  *net.DNSError
		cert *tls.CertificateVerificationError
		rec  tls.RecordHeaderError
		host x509.HostnameError
		auth x509.UnknownAuthorityError
		ne   net.Error
	)
	switch {
	case errors.Is(err, errBlocked):
		return errNotAllowed
	case errors.As(err, &dns) && !dns.IsTimeout:
		return "host not found"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return fmt.Sprintf("no answer within %d seconds", int(Timeout.Seconds()))
	case errors.As(err, &cert), errors.As(err, &host), errors.As(err, &auth):
		return "TLS certificate is not valid"
	case errors.As(err, &rec):
		return "TLS handshake failed"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	}
	return "connection failed"
}
