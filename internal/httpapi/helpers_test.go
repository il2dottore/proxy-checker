package httpapi_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/fetch"
	"proxyprobe/internal/httpapi"
	"proxyprobe/internal/netguard"
	"proxyprobe/internal/secret"
	"proxyprobe/internal/store"
	"proxyprobe/internal/store/pg"
	"proxyprobe/internal/testutil/redistest"
)

// offsetClock is the store's clock: real time plus an adjustable offset, so
// a test can create a check that expires soon while Redis, which expires
// keys by its own clock, stays in step.
type offsetClock struct{ offset atomic.Int64 }

func (c *offsetClock) Now() time.Time          { return time.Now().Add(time.Duration(c.offset.Load())) }
func (c *offsetClock) Set(d time.Duration)     { c.offset.Store(int64(d)) }
func (c *offsetClock) Advance(d time.Duration) { c.offset.Add(int64(d)) }

// enqueuer records the items each run queued instead of writing a stream.
type enqueuer struct {
	mu    sync.Mutex
	items map[uuid.UUID][]string
	runs  map[uuid.UUID]int
}

func (e *enqueuer) Enqueue(_ context.Context, id uuid.UUID, run int, itemIDs []string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.items[id] = append([]string(nil), itemIDs...)
	e.runs[id] = run
	return nil
}

func (e *enqueuer) Items(id uuid.UUID) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.items[id]...)
}

// staticCatalog is a fixed service catalogue.
type staticCatalog []pg.ServiceTarget

func (c staticCatalog) Enabled(context.Context) ([]pg.ServiceTarget, error) {
	return append([]pg.ServiceTarget(nil), c...), nil
}

var testCatalog = staticCatalog{
	{Code: "google", DisplayName: "Google", Sort: 1},
	{Code: "instagram", DisplayName: "Instagram", Sort: 2},
	{Code: "x", DisplayName: "X", Sort: 3},
}

type env struct {
	t     *testing.T
	rdb   *redis.Client
	st    *store.Store
	clock *offsetClock
	enq   *enqueuer
	srv   *httptest.Server
	deps  httpapi.Deps
}

func testBox(t *testing.T) *secret.Box {
	t.Helper()
	box, err := secret.New(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	require.NoError(t, err)
	return box
}

// newEnv starts Redis and an API server. Options adjust the dependencies
// before the server is built.
func newEnv(t *testing.T, opts ...func(*httpapi.Deps)) *env {
	t.Helper()
	rdb := redistest.Start(t)
	box := testBox(t)
	clock := &offsetClock{}
	st := store.New(rdb, box)
	st.SetNow(clock.Now)
	enq := &enqueuer{items: map[uuid.UUID][]string{}, runs: map[uuid.UUID]int{}}
	st.SetEnqueuer(enq.Enqueue)

	loopback := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	d := httpapi.Deps{
		Store:    st,
		RDB:      rdb,
		Services: testCatalog,
		Fetcher:  fetch.NewFetcher(netguard.New(nil, loopback, nil), "proxyprobe-test"),
		Box:      box,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	for _, o := range opts {
		o(&d)
	}
	srv := httptest.NewServer(httpapi.NewServer(d))
	t.Cleanup(srv.Close)
	return &env{t: t, rdb: rdb, st: st, clock: clock, enq: enq, srv: srv, deps: d}
}

func newID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	require.NoError(t, err)
	return id
}

// do sends a request with an optional JSON body and returns the response
// with its body read.
func (e *env) do(method, path string, body any, hdr ...string) (*http.Response, []byte) {
	e.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	case []byte:
		rd = bytes.NewReader(b)
	default:
		js, err := json.Marshal(b)
		require.NoError(e.t, err)
		rd = bytes.NewReader(js)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, rd)
	require.NoError(e.t, err)
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := e.srv.Client().Do(req)
	require.NoError(e.t, err)
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	require.NoError(e.t, err)
	return resp, data
}

func (e *env) create(id uuid.UUID, body map[string]any, hdr ...string) (*http.Response, map[string]any) {
	e.t.Helper()
	resp, data := e.do(http.MethodPost, "/api/v1/checks/"+id.String(), body, hdr...)
	return resp, decode(e.t, data)
}

func decode(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	require.NoError(t, json.Unmarshal(data, &m), "body: %s", data)
	return m
}

// requireProblem checks an RFC 7807 response and returns its body.
func requireProblem(t *testing.T, resp *http.Response, data []byte, status int, slug string) map[string]any {
	t.Helper()
	require.Equal(t, status, resp.StatusCode, "body: %s", data)
	require.Equal(t, "application/problem+json", resp.Header.Get("Content-Type"))
	p := decode(t, data)
	require.Equal(t, "urn:proxyprobe:problem:"+slug, p["type"])
	require.NotEmpty(t, p["title"])
	require.EqualValues(t, status, p["status"])
	return p
}

// fieldErrors returns the field names of a validation problem.
func fieldErrors(p map[string]any) []string {
	var out []string
	errs, _ := p["errors"].([]any)
	for _, e := range errs {
		m, _ := e.(map[string]any)
		f, _ := m["field"].(string)
		out = append(out, f)
	}
	return out
}

// startedItems creates and starts a check of n proxies and returns the
// queued item ids.
func (e *env) startedItems(id uuid.UUID, n int) []string {
	e.t.Helper()
	proxies := make([]string, n)
	for i := range proxies {
		proxies[i] = "10.0." + strconv.Itoa((i+1)/250) + "." + strconv.Itoa((i+1)%250+1) + ":8080"
	}
	resp, body := e.create(id, map[string]any{"proxies": proxies, "mode": "light"})
	require.Equal(e.t, http.StatusCreated, resp.StatusCode, "%v", body)
	items := e.enq.Items(id)
	require.Len(e.t, items, n)
	return items
}

// rowJSON is a minimal stored result row.
func rowJSON(item string, run int, stage string) []byte {
	b, _ := json.Marshal(map[string]any{
		"type": "result", "id": item, "run": run, "proxy": "10.0.0.1:8080",
		"stage": stage, "alive": true, "score": nil, "protocols": map[string]any{},
	})
	return b
}

func (e *env) applyRow(id uuid.UUID, item string, run int, stage string) {
	e.t.Helper()
	ok, _, err := e.st.ApplyRow(context.Background(), id, run, item, stage, true, false, rowJSON(item, run, stage))
	require.NoError(e.t, err)
	require.True(e.t, ok)
}
