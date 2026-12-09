package cloud

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func strs(ps []netip.Prefix) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.String())
	}
	return out
}

func TestParseCloudFormats(t *testing.T) {
	cases := []struct {
		name  string
		parse func(r *strings.Reader) ([]netip.Prefix, error)
		in    string
		want  []string
	}{
		{"aws", func(r *strings.Reader) ([]netip.Prefix, error) { return parseAWS(r) },
			`{"prefixes":[{"ip_prefix":"3.5.140.0/22","region":"x"}],"ipv6_prefixes":[{"ipv6_prefix":"2600:1f00::/24"}]}`,
			[]string{"3.5.140.0/22", "2600:1f00::/24"}},
		{"gcp", func(r *strings.Reader) ([]netip.Prefix, error) { return parseGCP(r) },
			`{"prefixes":[{"ipv4Prefix":"34.80.0.0/15"},{"ipv6Prefix":"2600:1900::/35"}]}`,
			[]string{"34.80.0.0/15", "2600:1900::/35"}},
		{"oracle", func(r *strings.Reader) ([]netip.Prefix, error) { return parseOracle(r) },
			`{"regions":[{"region":"a","cidrs":[{"cidr":"129.146.0.0/21","tags":["OCI"]},{"cidr":"130.35.0.0/20"}]}]}`,
			[]string{"129.146.0.0/21", "130.35.0.0/20"}},
		{"csv", func(r *strings.Reader) ([]netip.Prefix, error) { return parseCSVFirstCol(r) },
			"192.241.128.0/18,US,US-CA,San Francisco,94101\n2604:a880::/32,US,US-NY,New York,\nbad,line\n",
			[]string{"192.241.128.0/18", "2604:a880::/32"}},
		{"netset", func(r *strings.Reader) ([]netip.Prefix, error) { return parseNetset(r) },
			"# c\n173.245.48.0/20\n\n103.21.244.0/22 ; x\nnot-an-ip\n",
			[]string{"173.245.48.0/20", "103.21.244.0/22"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.parse(strings.NewReader(c.in))
			require.NoError(t, err)
			assert.Equal(t, c.want, strs(got))
		})
	}
	_, err := parseAWS(strings.NewReader("<html>"))
	assert.Error(t, err)
}

func TestLoadSourcesRepoFile(t *testing.T) {
	srcs, err := LoadSources("../../../data/cloud_ranges.yaml")
	require.NoError(t, err)
	assert.Len(t, srcs, 6)
}

func TestLoadSourcesInvalid(t *testing.T) {
	_, err := LoadSources("does-not-exist.yaml")
	assert.Error(t, err)
	assert.Error(t, Source{Name: "x", URL: "https://a/b", Format: "nope", Licence: "l"}.validate())
	assert.Error(t, Source{Name: "x", URL: "https://a/b", Format: "netset"}.validate())
}

type fake struct {
	mu    sync.Mutex
	paths map[string]func(w http.ResponseWriter)
}

func (f *fake) set(p string, h func(w http.ResponseWriter)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths[p] = h
}

func body(s string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) { _, _ = w.Write([]byte(s)) }
}

func newFake(t *testing.T) (*fake, *httptest.Server) {
	f := &fake{paths: map[string]func(http.ResponseWriter){}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		h := f.paths[r.URL.Path]
		f.mu.Unlock()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		h(w)
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func twoSources(url string) []Source {
	return []Source{
		{Name: "A", URL: url + "/a", Format: "netset", Licence: "x"},
		{Name: "B", URL: url + "/b", Format: "csv_first_col", Licence: "x"},
	}
}

func TestCloudKeepsOldOnFailure(t *testing.T) {
	failures := map[string]func(w http.ResponseWriter){
		"404":   func(w http.ResponseWriter) { http.Error(w, "gone", http.StatusNotFound) },
		"html":  body("<!DOCTYPE html>\n<html></html>\n"),
		"empty": body(""),
	}
	for name, fail := range failures {
		t.Run(name, func(t *testing.T) {
			f, srv := newFake(t)
			f.set("/a", body("10.1.0.0/16\n"))
			f.set("/b", body("10.2.0.0/16,US\n"))
			r := NewRefresher(twoSources(srv.URL), srv.Client())
			require.NoError(t, r.Refresh(context.Background()))
			assert.True(t, r.Contains(netip.MustParseAddr("10.1.2.3")))

			f.set("/a", fail)
			f.set("/b", body("10.3.0.0/16,US\n"))
			require.Error(t, r.Refresh(context.Background()))

			assert.True(t, r.Contains(netip.MustParseAddr("10.1.2.3")), "failed source keeps old table")
			assert.True(t, r.Contains(netip.MustParseAddr("10.3.0.1")), "good source updates")
			assert.False(t, r.Contains(netip.MustParseAddr("10.2.0.1")), "replaced prefixes dropped")
		})
	}
}

func TestColdStartFailureAndRun(t *testing.T) {
	f, srv := newFake(t)
	f.set("/b", body("10.2.0.0/16,US\n"))
	r := NewRefresher(twoSources(srv.URL), srv.Client())
	assert.False(t, r.Contains(netip.MustParseAddr("10.2.0.1")))
	require.Error(t, r.Refresh(context.Background()))
	assert.True(t, r.Contains(netip.MustParseAddr("10.2.0.1")))
	assert.False(t, r.Contains(netip.Addr{}))

	r2 := NewRefresher(twoSources(srv.URL)[1:], srv.Client())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r2.Run(ctx, 10*time.Millisecond)
	require.Eventually(t, func() bool { return r2.Contains(netip.MustParseAddr("10.2.0.1")) }, 2*time.Second, 10*time.Millisecond)
}
