package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/intel/blacklist"
	"proxyprobe/internal/intel/geo"
	"proxyprobe/internal/metrics"
	"proxyprobe/internal/parse"
	"proxyprobe/internal/rating"
	"proxyprobe/internal/store"
	"proxyprobe/internal/store/pg"
)

type fakeType struct{}

func (fakeType) Classify(netip.Addr, geo.Info) rating.IPType { return rating.Residential }

// pipeEnv is a pipeline fixture: an echo that serves the dual-stack name at
// "/", the IPv4-only name at "/v4", the IPv6-only name at "/v6" (always
// failing) and eleven service pages, of which /svc/3 answers 403.
type pipeEnv struct {
	env      *Env
	echo     *httptest.Server
	services []pg.ServiceTarget
	mu       sync.Mutex
	paths    map[string]int
	dualIP   string
	svcHit   chan struct{} // when set, service pages signal here and then hang
}

func newPipeEnv(t *testing.T) *pipeEnv {
	t.Helper()
	pe := &pipeEnv{paths: map[string]int{}, dualIP: "127.0.0.1"}
	echo := newEchoHandler(t, false, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pe.mu.Lock()
		pe.paths[r.URL.Path]++
		dual := pe.dualIP
		pe.mu.Unlock()
		switch {
		case strings.HasPrefix(r.URL.Path, "/svc/"):
			if pe.svcHit != nil {
				select {
				case pe.svcHit <- struct{}{}:
				default:
				}
				<-r.Context().Done()
				return
			}
			if r.URL.Path == "/svc/3" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte("hello marker"))
		case r.URL.Path == "/v4":
			_, _ = fmt.Fprint(w, `{"ip":"127.0.0.1"}`)
		case r.URL.Path == "/v6":
			w.WriteHeader(http.StatusBadGateway)
		default:
			_, _ = fmt.Fprintf(w, `{"ip":%q}`, dual)
		}
	}))
	pe.echo = echo
	pe.env = newEnv(t, echo)
	pe.env.EchoURLV4 = echo.URL + "/v4"
	pe.env.EchoURLV6 = echo.URL + "/v6"
	for i := range 11 {
		pe.services = append(pe.services, pg.ServiceTarget{
			Code: fmt.Sprintf("svc%d", i), DisplayName: fmt.Sprintf("S%d", i),
			ProbeURL: fmt.Sprintf("%s/svc/%d", echo.URL, i), Marker: "marker", Sort: i,
		})
	}
	return pe
}

func (pe *pipeEnv) count(path string) int {
	pe.mu.Lock()
	defer pe.mu.Unlock()
	return pe.paths[path]
}

func fakeIntel(blIPs *[]netip.Addr) Intel {
	var mu sync.Mutex
	return Intel{
		Geo: func(netip.Addr) geo.Info {
			return geo.Info{CountryCode: "MX", Country: "Mexico", Region: "Jalisco", City: "Guadalajara", ASN: 12345, Org: "x"}
		},
		Type: fakeType{},
		Blacklist: func(ip netip.Addr) blacklist.Result {
			if blIPs != nil {
				mu.Lock()
				*blIPs = append(*blIPs, ip)
				mu.Unlock()
			}
			return blacklist.Result{IP: ip}
		},
	}
}

func job(p parse.Proxy, mode rating.Mode, services []pg.ServiceTarget, selected ...string) Job {
	return Job{
		CheckID: "chk", Run: 1,
		Item:     store.Item{ID: "item1", Proxy: p},
		Settings: store.Settings{Mode: mode, TimeoutSec: 2, Services: selected},
		Services: services,
	}
}

func runRows(t *testing.T, pe *pipeEnv, j Job, in Intel) []Row {
	t.Helper()
	var rows []Row
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := pe.env.Run(ctx, j, in, nil, func(r Row) error { rows = append(rows, r); return nil })
	require.NoError(t, err)
	return rows
}

func proxyOf(ap netip.AddrPort, scheme string) parse.Proxy {
	return parse.Proxy{Scheme: scheme, Host: ap.Addr().String(), Port: ap.Port()}
}

// newMuxProxy serves SOCKS5 and HTTP CONNECT on one port by sniffing the
// first byte.
func newMuxProxy(t *testing.T) netip.AddrPort {
	t.Helper()
	socks := newSocks5Proxy(t, "", "")
	conn := newConnectProxy(t)
	return startListener(t, func(c net.Conn) {
		first := make([]byte, 1)
		if _, err := c.Read(first); err != nil {
			return
		}
		dst := conn
		if first[0] == 5 {
			dst = socks
		}
		up, err := net.Dial("tcp", dst.String())
		if err != nil {
			return
		}
		defer func() { _ = up.Close() }()
		_, _ = up.Write(first)
		pipe(c, up)
	})
}

// sameKeys fails the test when a and b differ in their JSON key sets.
func sameKeys(t *testing.T, path string, golden, actual any) {
	t.Helper()
	switch g := golden.(type) {
	case map[string]any:
		a, ok := actual.(map[string]any)
		if !ok {
			// A null where an object is expected is a mismatch only for non-null golden.
			t.Errorf("%s: want object, got %T", path, actual)
			return
		}
		for k := range g {
			if _, ok := a[k]; !ok {
				t.Errorf("%s: missing key %q", path, k)
			}
		}
		for k, av := range a {
			gv, ok := g[k]
			if !ok {
				t.Errorf("%s: unexpected key %q", path, k)
				continue
			}
			if (gv == nil) != (av == nil) {
				t.Errorf("%s.%s: null mismatch (golden %v, actual %v)", path, k, gv, av)
				continue
			}
			sameKeys(t, path+"."+k, gv, av)
		}
	case []any:
		a, ok := actual.([]any)
		if !ok {
			t.Errorf("%s: want array, got %T", path, actual)
			return
		}
		if len(g) > 0 {
			for i, el := range a {
				sameKeys(t, fmt.Sprintf("%s[%d]", path, i), g[0], el)
			}
		}
	}
}

func TestPipelineFullAlive(t *testing.T) {
	pe := newPipeEnv(t)
	p := proxyOf(newMuxProxy(t), "")
	rows := runRows(t, pe, job(p, rating.Full, pe.services), fakeIntel(nil))
	require.Len(t, rows, 2)

	part, done := rows[0], rows[1]
	assert.Equal(t, "protocols", part.Stage)
	assert.True(t, part.Alive)
	assert.Nil(t, part.Score)
	assert.Nil(t, part.Services)
	assert.Nil(t, part.ScoreBreakdown)

	assert.Equal(t, "done", done.Stage)
	require.NotNil(t, done.Score)
	assert.Equal(t, 4.3, *done.Score)
	require.NotNil(t, done.Services)
	assert.Equal(t, 10, done.Services.OK)
	assert.Equal(t, 11, done.Services.Total)
	require.NotNil(t, done.DisplayProtocol)
	assert.Equal(t, "socks5", *done.DisplayProtocol)
	assert.True(t, done.Protocols["http"].OK)
	for name, po := range done.Protocols {
		if po.OK {
			assert.Nil(t, po.Error, name)
		}
	}
	assert.True(t, done.Protocols["socks5"].OK)
	assert.Equal(t, p.HostPort(), done.Proxy)
	require.NotNil(t, done.ExitIPV4)
	assert.Equal(t, "127.0.0.1", *done.ExitIPV4)
	assert.Nil(t, done.ExitIPV6)
	assert.False(t, done.IPv6Capable)

	raw, err := json.Marshal(done)
	require.NoError(t, err)
	goldenRaw, err := os.ReadFile("testdata/row_full.json")
	require.NoError(t, err)
	var g, a any
	require.NoError(t, json.Unmarshal(goldenRaw, &g))
	require.NoError(t, json.Unmarshal(raw, &a))
	sameKeys(t, "row", g, a)
}

func TestPipelineDead(t *testing.T) {
	pe := newPipeEnv(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ap := netip.MustParseAddrPort(ln.Addr().String())
	require.NoError(t, ln.Close())

	rows := runRows(t, pe, job(proxyOf(ap, ""), rating.Full, pe.services), fakeIntel(nil))
	require.Len(t, rows, 1)
	r := rows[0]
	assert.False(t, r.Alive)
	assert.Equal(t, "done", r.Stage)
	assert.Nil(t, r.Score)
	assert.Nil(t, r.Geo)
	assert.Nil(t, r.IPType)
	assert.Nil(t, r.Blacklists)
	assert.Nil(t, r.Services)
	assert.Nil(t, r.ScoreBreakdown)
	assert.Nil(t, r.DisplayProtocol)
	require.Len(t, r.Protocols, 4)
	for name, p := range r.Protocols {
		assert.False(t, p.OK, name)
		require.NotNil(t, p.Error, name)
		assert.Equal(t, ErrorInfo{Code: "conn_refused", Text: "Connection refused"}, *p.Error, name)
	}
}

func TestPipelineLight(t *testing.T) {
	pe := newPipeEnv(t)
	p := proxyOf(newSocks5Proxy(t, "", ""), "")
	rows := runRows(t, pe, job(p, rating.Light, pe.services), fakeIntel(nil))
	require.Len(t, rows, 2)
	r := rows[1]
	assert.True(t, r.Alive)
	assert.Nil(t, r.Score)
	assert.Nil(t, r.Services)
	assert.Nil(t, r.ScoreBreakdown)
	require.NotNil(t, r.Blacklists)
	require.NotNil(t, r.ExitIPV4)
	assert.Equal(t, "127.0.0.1", *r.ExitIPV4)
	assert.Zero(t, pe.count("/v4"))
	assert.Zero(t, pe.count("/v6"))
	assert.Zero(t, pe.count("/svc/0"))
}

func TestPipelineCustom(t *testing.T) {
	pe := newPipeEnv(t)
	p := proxyOf(newSocks5Proxy(t, "", ""), "")
	// svc3 fails; selection order differs from catalogue order.
	rows := runRows(t, pe, job(p, rating.Custom, pe.services, "svc3", "svc1"), fakeIntel(nil))
	require.Len(t, rows, 2)
	r := rows[1]
	require.NotNil(t, r.Services)
	assert.Equal(t, 1, r.Services.OK)
	assert.Equal(t, 2, r.Services.Total)
	assert.Equal(t, "svc1", r.Services.Items[0].Code)
	assert.Equal(t, "svc3", r.Services.Items[1].Code)
	require.NotNil(t, r.ScoreBreakdown)
	assert.Equal(t, 1.0, r.ScoreBreakdown.Services)
}

func TestPipelineExplicitScheme(t *testing.T) {
	pe := newPipeEnv(t)
	p := proxyOf(newMuxProxy(t), "socks5")
	rows := runRows(t, pe, job(p, rating.Light, nil), fakeIntel(nil))
	require.Len(t, rows, 2)
	assert.Len(t, rows[1].Protocols, 1)
	assert.Contains(t, rows[1].Protocols, "socks5")
}

func TestPipelineBlacklistPrefersV4(t *testing.T) {
	pe := newPipeEnv(t)
	pe.dualIP = "::1"
	p := proxyOf(newSocks5Proxy(t, "", ""), "socks5")
	var looked []netip.Addr
	rows := runRows(t, pe, job(p, rating.Full, nil), fakeIntel(&looked))
	require.Len(t, rows, 2)
	require.Equal(t, []netip.Addr{netip.MustParseAddr("127.0.0.1")}, looked)
	assert.Equal(t, "127.0.0.1", rows[1].Blacklists.IP)
	require.NotNil(t, rows[1].Geo)
}

func TestPipelineNoCredentialLeak(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })

	pe := newPipeEnv(t)
	p := proxyOf(newSocks5Proxy(t, "u", "hunter2"), "socks5")
	p.Username, p.Password = "u", "hunter2"
	rows := runRows(t, pe, job(p, rating.Full, pe.services), fakeIntel(nil))
	require.Len(t, rows, 2)
	require.True(t, rows[1].Alive)

	raw, err := json.Marshal(rows)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "hunter2")
	assert.NotContains(t, logs.String(), "hunter2")
	assert.NotEmpty(t, logs.String())
}

func TestPipelineBlacklistHitShape(t *testing.T) {
	pe := newPipeEnv(t)
	p := proxyOf(newSocks5Proxy(t, "", ""), "socks5")
	in := fakeIntel(nil)
	in.Blacklist = func(ip netip.Addr) blacklist.Result {
		return blacklist.Result{IP: ip, Hits: []blacklist.Hit{{Name: "l1", Category: "spam"}}}
	}
	rows := runRows(t, pe, job(p, rating.Light, nil), in)
	require.Len(t, rows, 2)
	require.Equal(t, 1, rows[1].Blacklists.Count)

	goldenRaw, err := os.ReadFile("testdata/row_full.json")
	require.NoError(t, err)
	var g map[string]any
	require.NoError(t, json.Unmarshal(goldenRaw, &g))
	raw, err := json.Marshal(rows[1].Blacklists)
	require.NoError(t, err)
	var a any
	require.NoError(t, json.Unmarshal(raw, &a))
	sameKeys(t, "blacklists", g["blacklists"], a)
	lists := a.(map[string]any)["lists"].([]any)
	require.Len(t, lists, 1)
	assert.Equal(t, map[string]any{"name": "l1", "category": "spam"}, lists[0])
}

func TestPipelineCancelDuringProtocols(t *testing.T) {
	pe := newPipeEnv(t)
	// A proxy that accepts and never answers keeps every probe pending.
	ap := startListener(t, func(c net.Conn) { _, _ = io.Copy(io.Discard, c) })
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	var rows []Row
	j := job(proxyOf(ap, ""), rating.Full, pe.services)
	j.Settings.TimeoutSec = 30
	err := pe.env.Run(ctx, j, fakeIntel(nil), nil, func(r Row) error { rows = append(rows, r); return nil })
	require.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, rows)
}

func TestPipelineCancelDuringServices(t *testing.T) {
	pe := newPipeEnv(t)
	pe.svcHit = make(chan struct{}, 1)
	p := proxyOf(newSocks5Proxy(t, "", ""), "socks5")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { <-pe.svcHit; cancel() }()
	var rows []Row
	j := job(p, rating.Full, pe.services)
	j.Settings.TimeoutSec = 30
	err := pe.env.Run(ctx, j, fakeIntel(nil), nil, func(r Row) error { rows = append(rows, r); return nil })
	require.ErrorIs(t, err, context.Canceled)
	for _, r := range rows {
		assert.NotEqual(t, "done", r.Stage)
	}
}

// slotCounter is an Acquire hook that counts slots and enforces a limit.
type slotCounter struct {
	sem                     chan struct{}
	mu                      sync.Mutex
	acquired, released, max int
	held                    int
}

func newSlotCounter(limit int) *slotCounter {
	return &slotCounter{sem: make(chan struct{}, limit)}
}

func (s *slotCounter) Acquire(ctx context.Context) (func(), error) {
	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	s.mu.Lock()
	s.acquired++
	s.held++
	s.max = max(s.max, s.held)
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			s.released++
			s.held--
			s.mu.Unlock()
			<-s.sem
		})
	}, nil
}

func TestPipelineHoldsSlotPerProbe(t *testing.T) {
	pe := newPipeEnv(t)
	sc := newSlotCounter(2)
	pe.env.Acquire = sc.Acquire
	p := proxyOf(newMuxProxy(t), "")
	rows := runRows(t, pe, job(p, rating.Full, pe.services), fakeIntel(nil))
	require.Len(t, rows, 2)
	assert.Equal(t, 10, rows[1].Services.OK)
	// Four protocol probes, the IPv4 and IPv6 echo lookups and eleven services.
	assert.Equal(t, 4+2+11, sc.acquired)
	assert.Equal(t, sc.acquired, sc.released)
	assert.LessOrEqual(t, sc.max, 2)
}

func TestPipelineAcquireCancelled(t *testing.T) {
	pe := newPipeEnv(t)
	sc := newSlotCounter(1)
	sc.sem <- struct{}{} // the only slot is taken, so every probe waits
	pe.env.Acquire = sc.Acquire
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	var rows []Row
	err := pe.env.Run(ctx, job(proxyOf(newMuxProxy(t), ""), rating.Full, pe.services), fakeIntel(nil), nil,
		func(r Row) error { rows = append(rows, r); return nil })
	require.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, rows)
	assert.Zero(t, pe.count("/"))
}

// panicEvery makes the first n probes panic, the way a bug in parsing a hostile
// proxy's reply would.
func panicEvery(n int) func() {
	var mu sync.Mutex
	left := n
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if left > 0 {
			left--
			panic("secret-password")
		}
	}
}

func TestPipelineProtocolPanicBecomesFailure(t *testing.T) {
	pe := newPipeEnv(t)
	sc := newSlotCounter(2)
	pe.env.Acquire = sc.Acquire
	pe.env.beforeProbe = panicEvery(100)
	before := testutil.ToFloat64(metrics.ItemPanics)
	rows := runRows(t, pe, job(proxyOf(newMuxProxy(t), ""), rating.Full, pe.services), fakeIntel(nil))
	require.Len(t, rows, 1)
	r := rows[0]
	assert.Equal(t, "done", r.Stage)
	assert.False(t, r.Alive)
	require.Len(t, r.Protocols, 4)
	for name, p := range r.Protocols {
		assert.False(t, p.OK, name)
		require.NotNil(t, p.Error, name)
		assert.Equal(t, "conn_error", p.Error.Code)
		assert.Equal(t, "Connection error", p.Error.Text)
	}
	assert.InDelta(t, 4, testutil.ToFloat64(metrics.ItemPanics)-before, 0)
	assert.Equal(t, sc.acquired, sc.released, "every slot is released")
}

func TestPipelineServicePanicBecomesFailure(t *testing.T) {
	pe := newPipeEnv(t)
	sc := newSlotCounter(2)
	pe.env.Acquire = sc.Acquire
	// The protocol probes run before the partial row is emitted, so only
	// the service probes panic.
	var once sync.Once
	armed := make(chan struct{})
	pe.env.beforeProbe = func() {
		select {
		case <-armed:
			panic("secret-password")
		default:
		}
	}
	var rows []Row
	err := pe.env.Run(context.Background(), job(proxyOf(newMuxProxy(t), ""), rating.Full, pe.services), fakeIntel(nil), nil,
		func(r Row) error {
			once.Do(func() { close(armed) }) // the partial row precedes the service probes
			rows = append(rows, r)
			return nil
		})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	r := rows[1]
	assert.Equal(t, "done", r.Stage)
	require.NotNil(t, r.Services)
	assert.Zero(t, r.Services.OK)
	assert.Len(t, r.Services.Items, 11)
	assert.Equal(t, sc.acquired, sc.released, "every slot is released")
}
