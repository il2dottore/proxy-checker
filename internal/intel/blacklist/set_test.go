package blacklist

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
)

func testSet() *Set {
	return newSet([]Source{
		{Name: "a", Category: "attacks"},
		{Name: "b", Category: "spam"},
		{Name: "c", Category: "anonymiser"},
	}, map[string][]netip.Prefix{
		"a": pfx("1.2.3.0/24"),
		"b": pfx("1.2.3.4/32", "2001:db8:1:2::5/128"),
		"c": pfx("8.8.8.8/32"),
	})
}

func TestLookupV4Hits(t *testing.T) {
	r := testSet().Lookup(netip.MustParseAddr("1.2.3.4"))
	assert.Equal(t, []Hit{{"a", "attacks"}, {"b", "spam"}}, r.Hits)
	assert.False(t, r.LimitedData)
	assert.Equal(t, netip.MustParseAddr("1.2.3.4"), r.IP)
}

func TestLookupV4NoHits(t *testing.T) {
	r := testSet().Lookup(netip.MustParseAddr("4.4.4.4"))
	assert.Empty(t, r.Hits)
	assert.NotNil(t, r.Hits)
	assert.False(t, r.LimitedData)
}

func TestLookupV6Slash64(t *testing.T) {
	r := testSet().Lookup(netip.MustParseAddr("2001:db8:1:2::9"))
	assert.Equal(t, []Hit{{"b", "spam"}}, r.Hits)
	assert.True(t, r.LimitedData)
}

func TestLookupV6NoHits(t *testing.T) {
	r := testSet().Lookup(netip.MustParseAddr("2001:db8:9::1"))
	assert.Empty(t, r.Hits)
	assert.True(t, r.LimitedData)
}

func TestLookupMappedV4(t *testing.T) {
	r := testSet().Lookup(netip.MustParseAddr("::ffff:1.2.3.4"))
	assert.Equal(t, []Hit{{"a", "attacks"}, {"b", "spam"}}, r.Hits)
	assert.False(t, r.LimitedData)
	assert.Equal(t, netip.MustParseAddr("1.2.3.4"), r.IP)
}

func TestLookupEmptySet(t *testing.T) {
	var s Set
	assert.Empty(t, s.Lookup(netip.MustParseAddr("1.2.3.4")).Hits)
}
