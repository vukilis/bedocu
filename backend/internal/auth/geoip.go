package auth

import (
	"fmt"
	"net/netip"

	"github.com/oschwald/maxminddb-golang/v2"
)

// UnknownLocation is shown when no location can be resolved.
const UnknownLocation = "Unknown"

// GeoLocator resolves an IP to a human-readable "City, Country" location.
type GeoLocator interface {
	Locate(ip netip.Addr) string
}

// NoGeo is the GeoLocator used when no GeoIP database is configured.
type NoGeo struct{}

// Locate always returns UnknownLocation.
func (NoGeo) Locate(netip.Addr) string { return UnknownLocation }

// MaxMindGeo looks up locations in a local MaxMind (GeoLite2/GeoIP2 City or
// Country) .mmdb file. It never calls an external service.
type MaxMindGeo struct {
	r *maxminddb.Reader
}

// OpenGeoIP opens the .mmdb file at path.
func OpenGeoIP(path string) (*MaxMindGeo, error) {
	r, err := maxminddb.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open geoip db %q: %w", path, err)
	}
	return &MaxMindGeo{r: r}, nil
}

// Close releases the database.
func (g *MaxMindGeo) Close() error { return g.r.Close() }

type geoRecord struct {
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
	Country struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
}

// Locate returns "City, Country", "Country", or UnknownLocation.
func (g *MaxMindGeo) Locate(ip netip.Addr) string {
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return UnknownLocation
	}
	var rec geoRecord
	if err := g.r.Lookup(ip).Decode(&rec); err != nil {
		return UnknownLocation
	}
	return formatLocation(rec.City.Names["en"], rec.Country.Names["en"])
}

func formatLocation(city, country string) string {
	switch {
	case city != "" && country != "":
		return city + ", " + country
	case country != "":
		return country
	case city != "":
		return city
	}
	return UnknownLocation
}
