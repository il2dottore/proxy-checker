package blacklist

import (
	"archive/zip"
	"bytes"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pfx(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

func TestParseNetset(t *testing.T) {
	in := "# comment\n\n; another\n1.2.3.4\n10.0.0.0/8 ; SBL1\nnot an ip\n  \t\n2001:db8::/32\t# v6\n"
	got, err := parseNetset(strings.NewReader(in))
	require.NoError(t, err)
	assert.Equal(t, pfx("1.2.3.4/32", "10.0.0.0/8", "2001:db8::/32"), got)
}

func TestParseSpamhausJSON(t *testing.T) {
	in := `{"cidr":"2001:db8:100::/48","sblid":"SBL1","rir":"ripencc"}` + "\n" +
		`{"type":"metadata","timestamp":1700000000,"size":1}` + "\n"
	got, err := parseSpamhausJSON(strings.NewReader(in))
	require.NoError(t, err)
	assert.Equal(t, pfx("2001:db8:100::/48"), got)
}

func sfsZip(t *testing.T, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("listed_ip_1.txt")
	require.NoError(t, err)
	_, err = w.Write([]byte(body))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func TestParseSFSZip(t *testing.T) {
	got, err := parseSFSZip(sfsZip(t, "5.6.7.8\n9.9.9.9\n2001:db8::7\n"))
	require.NoError(t, err)
	assert.Equal(t, pfx("5.6.7.8/32", "9.9.9.9/32", "2001:db8::7/128"), got)
}

func TestParseSFSZipTruncated(t *testing.T) {
	z := sfsZip(t, "5.6.7.8\n")
	_, err := parseSFSZip(z[:len(z)/2])
	require.Error(t, err)
}

func stringsRepeat(s string, n int) string { return strings.Repeat(s, n) }
