// Package iptype labels an exit IP as mobile, residential or corporate from
// its ASN, organisation name and published cloud ranges.
package iptype

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"regexp"

	"go.yaml.in/yaml/v3"

	"proxyprobe/internal/intel/geo"
	"proxyprobe/internal/rating"
)

// Classifier labels an exit IP. It is an interface so a paid IP-type
// database can replace the list-based implementation without touching callers.
type Classifier interface {
	Classify(ip netip.Addr, info geo.Info) rating.IPType
}

// Lists classifies from ASN sets and a cloud-range table.
type Lists struct {
	Mobile, Hosting map[uint32]bool
	Cloud           interface{ Contains(netip.Addr) bool }
}

var _ Classifier = (*Lists)(nil)

var hostingOrg = regexp.MustCompile(`(?i)hosting|cloud|server|datacenter|vps`)

// Classify returns mobile for a mobile-carrier ASN; otherwise corporate for a
// hosting ASN, a cloud-range IP or a hosting-like org name; otherwise
// residential. Mobile wins over every corporate signal.
func (l *Lists) Classify(ip netip.Addr, info geo.Info) rating.IPType {
	if l.Mobile[info.ASN] {
		return rating.Mobile
	}
	if l.Hosting[info.ASN] ||
		(l.Cloud != nil && l.Cloud.Contains(ip)) ||
		hostingOrg.MatchString(info.Org) {
		return rating.Corporate
	}
	return rating.Residential
}

// LoadASNs reads a YAML file of the form `asns: [{asn: 21928, name: "..."}]`
// into a set.
func LoadASNs(path string) (map[uint32]bool, error) {
	b, err := os.ReadFile(path) //nolint:gosec // operator-supplied config path
	if err != nil {
		return nil, err
	}
	var doc struct {
		ASNs []struct {
			ASN  uint32 `yaml:"asn"`
			Name string `yaml:"name"`
		} `yaml:"asns"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("iptype: %s: %w", path, err)
	}
	if len(doc.ASNs) == 0 {
		return nil, errors.New("iptype: no asns in " + path)
	}
	out := make(map[uint32]bool, len(doc.ASNs))
	for i, a := range doc.ASNs {
		if a.ASN == 0 {
			return nil, fmt.Errorf("iptype: %s: entry %d has no asn", path, i)
		}
		out[a.ASN] = true
	}
	return out, nil
}
