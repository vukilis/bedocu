package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// urlSchemes maps the accepted BEDOCU_DB_URL schemes to drivers.
var urlSchemes = map[string]string{
	"postgres":   DriverPostgres,
	"postgresql": DriverPostgres,
	"mariadb":    DriverMariaDB,
	"mysql":      DriverMariaDB,
}

// ParseDatabaseURL parses a database URL: postgres:// (or postgresql://) or
// mariadb:// (or mysql://) user:password@host:port/name, with the optional
// query parameters sslmode and connect_timeout (seconds or a Go duration).
// Parts the URL leaves out stay zero. The error never contains the password.
func ParseDatabaseURL(raw string) (Database, error) {
	var d Database
	u, err := url.Parse(raw)
	if err != nil {
		// url.Error quotes the URL, password included: report only the cause.
		cause := err
		if ue, ok := errors.AsType[*url.Error](err); ok {
			cause = ue.Err
		}
		return d, fmt.Errorf("invalid URL: %w", cause)
	}
	driver, ok := urlSchemes[strings.ToLower(u.Scheme)]
	if !ok {
		return d, fmt.Errorf("unsupported scheme %q (use postgres:// or mariadb://)", u.Scheme)
	}
	d.Driver = driver
	d.Host = u.Hostname()
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return d, fmt.Errorf("invalid port %q", p)
		}
		d.Port = n
	}
	if u.User != nil {
		d.User = u.User.Username()
		d.Password, _ = u.User.Password()
	}
	name, err := url.PathUnescape(strings.TrimPrefix(u.EscapedPath(), "/"))
	if err != nil || strings.Contains(name, "/") {
		return d, fmt.Errorf("invalid database name %q", u.Path)
	}
	d.Name = name
	for k, vs := range u.Query() {
		v := ""
		if len(vs) > 0 {
			v = vs[len(vs)-1]
		}
		switch k {
		case "sslmode":
			d.SSLMode = strings.ToLower(v)
		case "connect_timeout":
			t, err := parseTimeout(v)
			if err != nil {
				return d, err
			}
			d.ConnectTimeout = t
		default:
			return d, fmt.Errorf("unsupported query parameter %q (only sslmode and connect_timeout)", k)
		}
	}
	return d, nil
}

// parseTimeout reads seconds ("30") or a Go duration ("30s", "2m").
func parseTimeout(v string) (time.Duration, error) {
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(n) * time.Second, nil
	}
	t, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("invalid connect_timeout %q (seconds or a duration like 60s)", v)
	}
	return t, nil
}

// applyURL overlays the parts a BEDOCU_DB_URL carries onto d.
func (d *Database) applyURL(raw string) error {
	u, err := ParseDatabaseURL(raw)
	if err != nil {
		return err
	}
	d.Driver = u.Driver
	if u.Host != "" {
		d.Host = u.Host
	}
	if u.Port != 0 {
		d.Port = u.Port
	}
	if u.Name != "" {
		d.Name = u.Name
	}
	if u.User != "" {
		d.User = u.User
	}
	if u.Password != "" {
		d.Password = u.Password
	}
	if u.SSLMode != "" {
		d.SSLMode = u.SSLMode
	}
	if u.ConnectTimeout != 0 {
		d.ConnectTimeout = u.ConnectTimeout
	}
	return nil
}
