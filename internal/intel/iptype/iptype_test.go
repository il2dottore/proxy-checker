package iptype

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/intel/geo"
	"proxyprobe/internal/rating"
)

type fakeCloud struct{ p netip.Prefix }

func (f fakeCloud) Contains(ip netip.Addr) bool { return f.p.Contains(ip) }

func TestClassify(t *testing.T) {
	l := &Lists{
		Mobile:  map[uint32]bool{21928: true},
		Hosting: map[uint32]bool{16509: true},
		Cloud:   fakeCloud{netip.MustParsePrefix("203.0.113.0/24")},
	}
	var c Classifier = l
	home := netip.MustParseAddr("198.51.100.7")
	cases := []struct {
		name string
		ip   netip.Addr
		info geo.Info
		want rating.IPType
	}{
		{"mobile asn", home, geo.Info{ASN: 21928, Org: "T-Mobile USA"}, rating.Mobile},
		{"hosting asn", home, geo.Info{ASN: 16509, Org: "Amazon"}, rating.Corporate},
		{"cloud range", netip.MustParseAddr("203.0.113.9"), geo.Info{ASN: 64500, Org: "Plain"}, rating.Corporate},
		{"org keyword", home, geo.Info{ASN: 64500, Org: "Acme VPS Ltd"}, rating.Corporate},
		{"mobile beats hosting org", home, geo.Info{ASN: 21928, Org: "Mobile Cloud Server Inc"}, rating.Mobile},
		{"residential", home, geo.Info{ASN: 64500, Org: "Example Broadband"}, rating.Residential},
		{"unknown geo", home, geo.Info{}, rating.Residential},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, c.Classify(tc.ip, tc.info))
		})
	}
}

func TestClassifyNilCloud(t *testing.T) {
	l := &Lists{}
	assert.Equal(t, rating.Residential, l.Classify(netip.MustParseAddr("1.1.1.1"), geo.Info{}))
}

func TestLoadASNsRepoFiles(t *testing.T) {
	for _, p := range []string{"../../../data/mobile_asns.yaml", "../../../data/hosting_asns.yaml"} {
		m, err := LoadASNs(p)
		require.NoError(t, err, p)
		assert.NotEmpty(t, m, p)
	}
	m, _ := LoadASNs("../../../data/mobile_asns.yaml")
	assert.True(t, m[21928])
}

func TestLoadASNsErrors(t *testing.T) {
	_, err := LoadASNs("missing.yaml")
	assert.Error(t, err)
}
