package geo

import (
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func names(en string) mmdbtype.Map { return mmdbtype.Map{"en": mmdbtype.String(en)} }

// replaceFile writes data next to path and renames it over path, the way
// geoipupdate replaces databases (never in place under a live mmap).
func replaceFile(t *testing.T, path string, data []byte) {
	t.Helper()
	tmp := path + ".tmp"
	require.NoError(t, os.WriteFile(tmp, data, 0o600))
	require.NoError(t, os.Rename(tmp, path))
}

func writeTree(t *testing.T, path, dbType string, recs map[string]mmdbtype.Map) {
	t.Helper()
	tree, err := mmdbwriter.New(mmdbwriter.Options{DatabaseType: dbType, IncludeReservedNetworks: true, RecordSize: 28})
	require.NoError(t, err)
	for cidr, rec := range recs {
		_, n, err := net.ParseCIDR(cidr)
		require.NoError(t, err)
		require.NoError(t, tree.Insert(n, rec))
	}
	f, err := os.CreateTemp(filepath.Dir(path), "mmdb")
	require.NoError(t, err)
	_, err = tree.WriteTo(f)
	require.NoError(t, err)
	require.NoError(t, f.Close())
	require.NoError(t, os.Rename(f.Name(), path))
}

// writeDBs writes the City and ASN test databases; gbCity names the GB city.
func writeDBs(t *testing.T, dir, gbCity string) (string, string) {
	t.Helper()
	city := filepath.Join(dir, "GeoLite2-City.mmdb")
	asn := filepath.Join(dir, "GeoLite2-ASN.mmdb")
	writeTree(t, city, "GeoLite2-City", map[string]mmdbtype.Map{
		"81.2.69.0/24": {
			"country":      mmdbtype.Map{"iso_code": mmdbtype.String("GB"), "names": names("United Kingdom")},
			"subdivisions": mmdbtype.Slice{mmdbtype.Map{"names": names("England")}},
			"city":         mmdbtype.Map{"names": names(gbCity)},
		},
		"2001:db8:1::/48": {
			"country": mmdbtype.Map{"iso_code": mmdbtype.String("DE"), "names": names("Germany")},
		},
	})
	writeTree(t, asn, "GeoLite2-ASN", map[string]mmdbtype.Map{
		"81.2.69.0/24": {
			"autonomous_system_number":       mmdbtype.Uint32(64500),
			"autonomous_system_organization": mmdbtype.String("Example Net"),
		},
		"2001:db8:1::/48": {
			"autonomous_system_number":       mmdbtype.Uint32(64501),
			"autonomous_system_organization": mmdbtype.String("Example6"),
		},
	})
	return city, asn
}

func openTest(t *testing.T) (*DB, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	city, asn := writeDBs(t, dir, "London")
	db, err := Open(city, asn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, dir, city, asn
}

var london = Info{CountryCode: "GB", Country: "United Kingdom", Region: "England", City: "London", ASN: 64500, Org: "Example Net"}

func TestGeoLookupV4(t *testing.T) {
	db, _, _, _ := openTest(t)
	assert.Equal(t, london, db.Lookup(netip.MustParseAddr("81.2.69.160")))
	assert.Equal(t, london, db.Lookup(netip.MustParseAddr("::ffff:81.2.69.160")))
}

func TestGeoLookupV6(t *testing.T) {
	db, _, _, _ := openTest(t)
	assert.Equal(t, Info{CountryCode: "DE", Country: "Germany", ASN: 64501, Org: "Example6"},
		db.Lookup(netip.MustParseAddr("2001:db8:1::42")))
}

func TestGeoUnknown(t *testing.T) {
	db, _, _, _ := openTest(t)
	assert.Equal(t, Info{}, db.Lookup(netip.MustParseAddr("192.0.2.1")))
	assert.Equal(t, Info{}, db.Lookup(netip.Addr{}))
}

func TestGeoReloadSwap(t *testing.T) {
	db, dir, _, _ := openTest(t)
	writeDBs(t, dir, "Leeds")
	require.NoError(t, db.Reload())
	assert.Equal(t, "Leeds", db.Lookup(netip.MustParseAddr("81.2.69.160")).City)
}

func TestGeoReloadBadFile(t *testing.T) {
	db, _, city, asn := openTest(t)
	replaceFile(t, city, []byte("garbage"))
	replaceFile(t, asn, []byte("garbage"))
	require.Error(t, db.Reload())
	assert.Equal(t, "London", db.Lookup(netip.MustParseAddr("81.2.69.160")).City)
}

func TestGeoOpenMissing(t *testing.T) {
	_, err := Open(filepath.Join(t.TempDir(), "nope.mmdb"), filepath.Join(t.TempDir(), "nope2.mmdb"))
	require.Error(t, err)
}

func TestGeoWatch(t *testing.T) {
	db, dir, city, _ := openTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go db.Watch(ctx, 20*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	writeDBs(t, dir, "Leeds")
	future := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(city, future, future))
	require.Eventually(t, func() bool {
		return db.Lookup(netip.MustParseAddr("81.2.69.160")).City == "Leeds"
	}, 2*time.Second, 20*time.Millisecond)
}

// TestGeoCloseKeepsInFlightReaders: a lookup that loaded the readers just
// before Close must still be able to use them (no immediate unmap).
func TestGeoCloseKeepsInFlightReaders(t *testing.T) {
	db, _, _, _ := openTest(t)
	r := db.cur.Load()
	require.NoError(t, db.Close())
	assert.True(t, r.city.Lookup(netip.MustParseAddr("81.2.69.160")).Found())
	assert.Equal(t, Info{}, db.Lookup(netip.MustParseAddr("81.2.69.160")))
}
