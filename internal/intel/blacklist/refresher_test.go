package blacklist

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSources serves per-path bodies that a test can swap between refreshes.
type fakeSources struct {
	mu    sync.Mutex
	paths map[string]func(w http.ResponseWriter)
}

func (f *fakeSources) set(path string, h func(w http.ResponseWriter)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths[path] = h
}

func body(s string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) { _, _ = w.Write([]byte(s)) }
}

func newFake(t *testing.T) (*fakeSources, *httptest.Server) {
	f := &fakeSources{paths: map[string]func(http.ResponseWriter){}}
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
		{Name: "A", URL: url + "/a", Format: "netset", Category: "attacks", Licence: "x"},
		{Name: "B", URL: url + "/b", Format: "netset", Category: "spam", Licence: "x"},
	}
}

func hitNames(r Result) []string {
	var out []string
	for _, h := range r.Hits {
		out = append(out, h.Name)
	}
	return out
}

func TestRefreshKeepsOldOnFailure(t *testing.T) {
	failures := map[string]func(w http.ResponseWriter){
		"404":   func(w http.ResponseWriter) { http.Error(w, "gone", http.StatusNotFound) },
		"html":  body("<!DOCTYPE html>\n<html><body>Rate limited</body></html>\n"),
		"empty": body(""),
	}
	for name, fail := range failures {
		t.Run(name, func(t *testing.T) {
			f, srv := newFake(t)
			f.set("/a", body("1.1.1.1\n"))
			f.set("/b", body("2.2.2.2\n"))
			r := NewRefresher(twoSources(srv.URL), srv.Client())
			require.NoError(t, r.Refresh(context.Background()))

			f.set("/a", fail)
			f.set("/b", body("3.3.3.3\n"))
			err := r.Refresh(context.Background())
			require.Error(t, err)

			s := r.Current()
			assert.Equal(t, []string{"A"}, hitNames(s.Lookup(netip.MustParseAddr("1.1.1.1"))))
			assert.Equal(t, []string{"B"}, hitNames(s.Lookup(netip.MustParseAddr("3.3.3.3"))))
			assert.Empty(t, s.Lookup(netip.MustParseAddr("2.2.2.2")).Hits)

			st := r.Status()
			require.Len(t, st, 2)
			assert.Equal(t, "A", st[0].Name)
			assert.NotEmpty(t, st[0].LastError)
			assert.Equal(t, 1, st[0].EntryCount)
			assert.Empty(t, st[1].LastError)
			assert.False(t, st[1].LastSyncedAt.IsZero())
		})
	}
}

func TestRefreshTruncatedZip(t *testing.T) {
	f, srv := newFake(t)
	z := sfsZip(t, "1.1.1.1\n")
	f.set("/a", body(string(z[:len(z)/2])))
	r := NewRefresher([]Source{{Name: "A", URL: srv.URL + "/a", Format: "sfs_zip", Category: "spam", Licence: "x"}}, srv.Client())
	require.Error(t, r.Refresh(context.Background()))
	assert.NotEmpty(t, r.Status()[0].LastError)
}

func TestRefreshColdStartFailure(t *testing.T) {
	f, srv := newFake(t)
	f.set("/b", body("2.2.2.2\n"))
	r := NewRefresher(twoSources(srv.URL), srv.Client())
	require.NotNil(t, r.Current())
	require.Error(t, r.Refresh(context.Background()))
	s := r.Current()
	require.NotNil(t, s)
	assert.Equal(t, []string{"B"}, hitNames(s.Lookup(netip.MustParseAddr("2.2.2.2"))))
	assert.Empty(t, s.Lookup(netip.MustParseAddr("1.1.1.1")).Hits)
}

func TestRefreshBodyCap(t *testing.T) {
	old := maxBody
	maxBody = 64
	defer func() { maxBody = old }()
	f, srv := newFake(t)
	f.set("/a", body(stringsRepeat("1.1.1.1\n", 100)))
	r := NewRefresher(twoSources(srv.URL)[:1], srv.Client())
	require.Error(t, r.Refresh(context.Background()))
}

func TestRefreshConcurrentLookup(t *testing.T) {
	f, srv := newFake(t)
	f.set("/a", body("1.1.1.1\n"))
	f.set("/b", body("2.2.2.2\n"))
	r := NewRefresher(twoSources(srv.URL), srv.Client())
	var stop atomic.Bool
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stop.Load() {
				_ = r.Current().Lookup(netip.MustParseAddr("1.1.1.1"))
				_ = r.Status()
			}
		}()
	}
	for i := 0; i < 20; i++ {
		require.NoError(t, r.Refresh(context.Background()))
	}
	stop.Store(true)
	wg.Wait()
}

func TestRunRefreshesPeriodically(t *testing.T) {
	f, srv := newFake(t)
	var n atomic.Int32
	f.set("/a", func(w http.ResponseWriter) { n.Add(1); _, _ = w.Write([]byte("1.1.1.1\n")) })
	r := NewRefresher(twoSources(srv.URL)[:1], srv.Client())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx, 20*time.Millisecond)
	require.Eventually(t, func() bool { return n.Load() >= 3 }, 2*time.Second, 10*time.Millisecond)
}

// TestStatusDuringRefresh: Status and Current must not wait for a slow fetch.
func TestStatusDuringRefresh(t *testing.T) {
	f, srv := newFake(t)
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	f.set("/a", func(w http.ResponseWriter) {
		started <- struct{}{}
		<-release
		_, _ = w.Write([]byte("1.1.1.1\n"))
	})
	r := NewRefresher(twoSources(srv.URL)[:1], srv.Client())
	done := make(chan error, 1)
	go func() { done <- r.Refresh(context.Background()) }()
	<-started
	got := make(chan []SourceStatus, 1)
	go func() { got <- r.Status() }()
	select {
	case st := <-got:
		assert.Len(t, st, 1)
	case <-time.After(500 * time.Millisecond):
		t.Error("Status blocked during refresh")
	}
	close(release)
	require.NoError(t, <-done)
	assert.Equal(t, 1, r.Status()[0].EntryCount)
}
