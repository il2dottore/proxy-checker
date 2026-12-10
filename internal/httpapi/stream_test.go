package httpapi_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/httpapi"
	"proxyprobe/internal/metrics"
	"proxyprobe/internal/store"
)

// streamReader follows a check's stream line by line.
type streamReader struct {
	t      *testing.T
	resp   *http.Response
	lines  chan map[string]any
	closed chan struct{}
	cancel context.CancelFunc
}

func (e *env) openStream(id uuid.UUID) *streamReader {
	e.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.srv.URL+"/api/v1/checks/"+id.String()+"/stream", nil)
	require.NoError(e.t, err)
	resp, err := e.srv.Client().Do(req)
	require.NoError(e.t, err)
	require.Equal(e.t, http.StatusOK, resp.StatusCode)
	assert.Equal(e.t, "application/x-ndjson", resp.Header.Get("Content-Type"))
	assert.Equal(e.t, "no-cache", resp.Header.Get("Cache-Control"))
	assert.Equal(e.t, "no", resp.Header.Get("X-Accel-Buffering"))
	s := &streamReader{t: e.t, resp: resp, lines: make(chan map[string]any, 100), closed: make(chan struct{}), cancel: cancel}
	go func() {
		defer close(s.closed)
		defer close(s.lines)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			var m map[string]any
			if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
				m = map[string]any{"type": "unparsable", "raw": sc.Text()}
			}
			s.lines <- m
		}
	}()
	e.t.Cleanup(func() { cancel(); _ = resp.Body.Close() })
	return s
}

// next returns the next line, failing when none arrives in time or the
// stream ends.
func (s *streamReader) next(timeout time.Duration) map[string]any {
	s.t.Helper()
	select {
	case m, ok := <-s.lines:
		require.True(s.t, ok, "stream ended early")
		return m
	case <-time.After(timeout):
		s.t.Fatalf("no stream line within %v", timeout)
		return nil
	}
}

// requireEnd waits for the server to end the stream with no further line.
func (s *streamReader) requireEnd(timeout time.Duration) {
	s.t.Helper()
	select {
	case m, ok := <-s.lines:
		require.False(s.t, ok, "unexpected line %v", m)
	case <-time.After(timeout):
		s.t.Fatalf("stream still open after %v", timeout)
	}
}

// quiet asserts that no line other than heartbeats arrives for d.
func (s *streamReader) quiet(d time.Duration) {
	s.t.Helper()
	deadline := time.After(d)
	for {
		select {
		case m, ok := <-s.lines:
			require.True(s.t, ok, "stream ended early")
			require.Equal(s.t, "heartbeat", m["type"], "unexpected line %v", m)
		case <-deadline:
			return
		}
	}
}

func TestStreamReplayThenLive(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := newID(t)
	items := e.startedItems(id, 3)
	e.applyRow(id, items[0], 1, "done")
	e.applyRow(id, items[1], 1, "protocols")

	s := e.openStream(id)
	assert.Equal(t, map[string]any{"type": "progress", "total": 3.0, "checked": 2.0, "alive": 2.0, "rated": 0.0}, s.next(time.Second))
	got := map[string]string{}
	for range 2 {
		m := s.next(time.Second)
		require.Equal(t, "result", m["type"])
		got[m["id"].(string)] = m["stage"].(string)
	}
	assert.Equal(t, map[string]string{items[0]: "done", items[1]: "protocols"}, got)
	s.quiet(100 * time.Millisecond)

	e.applyRow(id, items[2], 1, "protocols")
	m := s.next(time.Second)
	assert.Equal(t, "result", m["type"])
	assert.Equal(t, items[2], m["id"])

	e.applyRow(id, items[1], 1, "done")
	e.applyRow(id, items[2], 1, "done")
	// Items finish concurrently, so a worker's progress line can follow done;
	// it must not be written.
	require.NoError(t, e.rdb.Publish(context.Background(), store.EventsChannel(id), `{"type":"progress","total":3,"checked":2,"alive":2,"rated":0}`).Err())
	var tail []map[string]any
	for {
		m := s.next(time.Second)
		tail = append(tail, m)
		if m["type"] == "done" {
			break
		}
	}
	require.GreaterOrEqual(t, len(tail), 3)
	assert.Equal(t, map[string]any{"type": "progress", "total": 3.0, "checked": 3.0, "alive": 3.0, "rated": 0.0}, tail[len(tail)-2],
		"a fresh progress line comes right before done")
	s.requireEnd(time.Second)
}

func TestStreamDoneOnOpen(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := newID(t)
	items := e.startedItems(id, 1)
	e.applyRow(id, items[0], 1, "done")

	s := e.openStream(id)
	final := map[string]any{"type": "progress", "total": 1.0, "checked": 1.0, "alive": 1.0, "rated": 0.0}
	assert.Equal(t, final, s.next(time.Second))
	assert.Equal(t, "result", s.next(time.Second)["type"])
	assert.Equal(t, final, s.next(time.Second))
	assert.Equal(t, map[string]any{"type": "done"}, s.next(time.Second))
	s.requireEnd(time.Second)
}

func TestStreamPendingHeartbeats(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(d *httpapi.Deps) { d.Heartbeat = 50 * time.Millisecond })
	id := newID(t)
	resp, _ := e.create(id, map[string]any{"proxies": []string{"1.2.3.4:8080"}, "start": false})
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	s := e.openStream(id)
	for range 3 {
		assert.Equal(t, map[string]any{"type": "heartbeat"}, s.next(time.Second))
	}
}

func TestStreamResetThenNewRun(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := newID(t)
	items := e.startedItems(id, 2)
	e.applyRow(id, items[0], 1, "done")

	s := e.openStream(id)
	assert.Equal(t, "progress", s.next(time.Second)["type"])
	assert.Equal(t, "result", s.next(time.Second)["type"])

	// Finish the run without the done event reaching the stream, as when
	// the stream opened between the last row and the recheck.
	require.NoError(t, e.rdb.HSet(context.Background(), "check:"+id.String(), "status", "done").Err())
	_, err := e.st.Recheck(context.Background(), id)
	require.NoError(t, err)
	ch := store.EventsChannel(id)
	require.NoError(t, e.rdb.Publish(context.Background(), ch, rowJSON(items[1], 1, "done")).Err())
	e.applyRow(id, items[1], 2, "protocols")

	assert.Equal(t, map[string]any{"type": "reset", "run": 2.0}, s.next(time.Second))
	m := s.next(time.Second)
	assert.Equal(t, "result", m["type"])
	assert.EqualValues(t, 2, m["run"])
	assert.Equal(t, items[1], m["id"])
	s.quiet(200 * time.Millisecond)
}

func TestStreamExpiryCloses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := newID(t)
	e.clock.Set(-store.TTL + 200*time.Millisecond)
	resp, _ := e.create(id, map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	e.clock.Set(0)

	opened := time.Now()
	s := e.openStream(id)
	assert.Equal(t, "progress", s.next(time.Second)["type"])
	s.requireEnd(time.Second)
	assert.Less(t, time.Since(opened), 500*time.Millisecond)

	resp, data := e.do(http.MethodGet, "/api/v1/checks/"+id.String(), nil)
	requireProblem(t, resp, data, http.StatusGone, "check-expired")
}

func TestStreamClientGoneReleases(t *testing.T) {
	e := newEnv(t)
	id := newID(t)
	e.startedItems(id, 1)
	before := testutil.ToFloat64(metrics.OpenStreams)

	s := e.openStream(id)
	assert.Equal(t, "progress", s.next(time.Second)["type"])
	require.Eventually(t, func() bool {
		n, err := e.rdb.PubSubNumSub(context.Background(), store.EventsChannel(id)).Result()
		return err == nil && n[store.EventsChannel(id)] == 1
	}, time.Second, 10*time.Millisecond)
	assert.Equal(t, before+1, testutil.ToFloat64(metrics.OpenStreams))

	s.cancel()
	require.Eventually(t, func() bool {
		n, err := e.rdb.PubSubNumSub(context.Background(), store.EventsChannel(id)).Result()
		return err == nil && n[store.EventsChannel(id)] == 0
	}, 2*time.Second, 10*time.Millisecond, "the subscription is closed when the client leaves")
	require.Eventually(t, func() bool { return testutil.ToFloat64(metrics.OpenStreams) == before }, time.Second, 10*time.Millisecond)
}

func TestStreamStopEnds(t *testing.T) {
	t.Parallel()
	stop := make(chan struct{})
	e := newEnv(t, func(d *httpapi.Deps) { d.Stop = stop })
	id := newID(t)
	e.startedItems(id, 1)
	s := e.openStream(id)
	assert.Equal(t, "progress", s.next(time.Second)["type"])
	close(stop)
	s.requireEnd(time.Second)
}

func TestStreamSlowClientLargeReplay(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(d *httpapi.Deps) { d.StreamWriteTimeout = 300 * time.Millisecond })
	id := newID(t)
	e.startedItems(id, 1)
	// Rows far larger than the socket buffers, so the replay can only
	// finish as fast as the client reads.
	const rows = 6000
	pad := strings.Repeat("p", 4000)
	pipe := e.rdb.Pipeline()
	for i := range rows {
		item := "item" + strconv.Itoa(i)
		b, _ := json.Marshal(map[string]any{"type": "result", "id": item, "run": 1, "stage": "done", "pad": pad})
		pipe.HSet(context.Background(), "check:"+id.String()+":rows", item, b)
	}
	_, err := pipe.Exec(context.Background())
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodGet, e.srv.URL+"/api/v1/checks/"+id.String()+"/stream", nil)
	require.NoError(t, err)
	resp, err := e.srv.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	// Read about 13 MB/s: the whole replay takes well over the write
	// timeout, each chunk of it well under.
	buf := make([]byte, 64<<10)
	lines, deadline := 0, time.Now().Add(30*time.Second)
	for lines < rows+1 && time.Now().Before(deadline) {
		n, err := resp.Body.Read(buf)
		lines += bytes.Count(buf[:n], []byte{'\n'})
		if err != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	assert.Equal(t, rows+1, lines, "progress plus every stored row")
}

func TestStreamRecoversLostDone(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(d *httpapi.Deps) { d.Heartbeat = 50 * time.Millisecond })
	id := newID(t)
	items := e.startedItems(id, 1)
	s := e.openStream(id)
	assert.Equal(t, "progress", s.next(time.Second)["type"])

	// The run finishes but neither the row nor the done event reaches the
	// stream, as when Pub/Sub drops them.
	key := "check:" + id.String()
	require.NoError(t, e.rdb.HSet(context.Background(), key+":rows", items[0], rowJSON(items[0], 1, "done")).Err())
	require.NoError(t, e.rdb.HSet(context.Background(), key, "status", "done", "checked", 1, "alive", 1, "finalized", 1).Err())

	var got []map[string]any
	deadline := time.Now().Add(3 * time.Second)
	for {
		require.True(t, time.Now().Before(deadline), "no done line; got %v", got)
		m := s.next(2 * time.Second)
		if m["type"] == "heartbeat" {
			continue
		}
		got = append(got, m)
		if m["type"] == "done" {
			break
		}
	}
	require.Len(t, got, 3, "%v", got)
	assert.Equal(t, "result", got[0]["type"], "rows missed on the way are sent again")
	assert.Equal(t, items[0], got[0]["id"])
	assert.Equal(t, map[string]any{"type": "progress", "total": 1.0, "checked": 1.0, "alive": 1.0, "rated": 0.0}, got[1])
	s.requireEnd(time.Second)
}
