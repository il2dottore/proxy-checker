package queue

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/metrics"
	"proxyprobe/internal/parse"
	"proxyprobe/internal/probe"
	"proxyprobe/internal/rating"
	"proxyprobe/internal/secret"
	"proxyprobe/internal/store"
	"proxyprobe/internal/testutil/redistest"
)

// clock is a settable time source for the store; it starts at real time
// because Redis expires keys by its own clock.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

type fixture struct {
	rdb *redis.Client
	st  *store.Store
	clk *clock
	ctx context.Context
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	rdb := redistest.Start(t)
	box, err := secret.New(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	require.NoError(t, err)
	st := store.New(rdb, box)
	clk := &clock{t: time.Now().UTC()}
	st.SetNow(clk.Now)
	st.SetEnqueuer(Enqueue(rdb))
	return &fixture{rdb: rdb, st: st, clk: clk, ctx: context.Background()}
}

// newCheck creates a check with n proxies; it is started when start is set.
func (f *fixture) newCheck(t *testing.T, n int, start bool) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	require.NoError(t, err)
	ps := make([]parse.Proxy, n)
	for i := range ps {
		ps[i] = parse.Proxy{Scheme: "socks5", Host: fmt.Sprintf("10.0.%d.%d", i/256, i%256), Port: 1080, Username: "user", Password: "hunter2"}
	}
	set := store.Settings{Mode: rating.Light, TimeoutSec: 10, Source: "paste", Locale: "en"}
	_, _, err = f.st.Create(f.ctx, id, set, ps, 0, 0)
	require.NoError(t, err)
	if start {
		_, err = f.st.Start(f.ctx, id)
		require.NoError(t, err)
	}
	return id
}

func (f *fixture) worker(consumer string, global int) *Worker {
	return &Worker{
		RDB: f.rdb, Store: f.st, Slots: NewSlots(global, global),
		Consumer: consumer, ReclaimIdle: time.Minute,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// recorder is a fake pipeline: it emits one final row per job and records
// the jobs in completion order.
type recorder struct {
	mu    sync.Mutex
	jobs  []probe.Job
	delay time.Duration
}

func (r *recorder) run(ctx context.Context, j probe.Job, emit func(probe.Row) error) error {
	if r.delay > 0 {
		select {
		case <-time.After(r.delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	err := emit(probe.Row{Type: "result", ID: j.Item.ID, Run: j.Run, Proxy: j.Item.Proxy.HostPort(), Stage: probe.StageDone, Alive: true})
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.jobs = append(r.jobs, j)
	r.mu.Unlock()
	return nil
}

func (r *recorder) Jobs() []probe.Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]probe.Job(nil), r.jobs...)
}

// start runs w until the test ends and returns a function that stops it and
// waits for Run to return.
func start(t *testing.T, w *Worker) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	var once sync.Once
	var err error
	stop = func() error {
		once.Do(func() {
			cancel()
			select {
			case err = <-done:
			case <-time.After(10 * time.Second):
				err = fmt.Errorf("worker did not stop")
			}
		})
		return err
	}
	t.Cleanup(func() { _ = stop() })
	return stop
}

func (f *fixture) status(t *testing.T, id uuid.UUID) string {
	t.Helper()
	m, err := f.st.Get(f.ctx, id)
	if err != nil {
		return err.Error()
	}
	return m.Status
}

func queueLen(t *testing.T, f *fixture, id uuid.UUID) int64 {
	t.Helper()
	n, err := f.rdb.XLen(f.ctx, StreamKey(id)).Result()
	require.NoError(t, err)
	return n
}

func isActive(t *testing.T, f *fixture, id uuid.UUID) bool {
	t.Helper()
	ok, err := f.rdb.SIsMember(f.ctx, store.ActiveKey, id.String()).Result()
	require.NoError(t, err)
	return ok
}

func TestEnqueueQueuesItemsAndMarksActive(t *testing.T) {
	f := newFixture(t)
	id := f.newCheck(t, 3, true)
	assert.EqualValues(t, 3, queueLen(t, f, id))
	assert.True(t, isActive(t, f, id))

	ttl, err := f.rdb.PTTL(f.ctx, StreamKey(id)).Result()
	require.NoError(t, err)
	assert.Greater(t, ttl, 29*time.Minute)
	assert.LessOrEqual(t, ttl, store.TTL)

	msgs, err := f.rdb.XRange(f.ctx, StreamKey(id), "-", "+").Result()
	require.NoError(t, err)
	for _, m := range msgs {
		assert.Equal(t, "1", m.Values["run"])
		assert.NotEmpty(t, m.Values["item"])
		for _, v := range m.Values {
			assert.NotContains(t, v, "hunter2")
		}
	}
}

func TestEnqueueDoesNotResurrectFinishedCheck(t *testing.T) {
	f := newFixture(t)
	id := f.newCheck(t, 1, false)
	// The check is still pending, so it must not become active.
	require.NoError(t, Enqueue(f.rdb)(f.ctx, id, 1, []string{"x"}))
	assert.False(t, isActive(t, f, id))

	gone, err := uuid.NewV7()
	require.NoError(t, err)
	require.NoError(t, Enqueue(f.rdb)(f.ctx, gone, 1, []string{"x"}))
	assert.False(t, isActive(t, f, gone))
}

func TestFairness(t *testing.T) {
	f := newFixture(t)
	a := f.newCheck(t, 1000, true)
	b := f.newCheck(t, 10, true)

	rec := &recorder{delay: time.Millisecond}
	w := f.worker("w1", 4)
	w.runItem = rec.run
	stop := start(t, w)

	countB := func() int {
		n := 0
		for _, j := range rec.Jobs() {
			if j.CheckID == b.String() {
				n++
			}
		}
		return n
	}
	require.Eventually(t, func() bool { return countB() == 10 }, 30*time.Second, 10*time.Millisecond)
	require.NoError(t, stop())
	assert.Equal(t, store.StatusDone, f.status(t, b))

	aDone, bDone := 0, 0
	for _, j := range rec.Jobs() {
		switch j.CheckID {
		case a.String():
			aDone++
		case b.String():
			bDone++
			if bDone == 10 {
				assert.Less(t, aDone, 100, "check B finished after check A's 100th item")
			}
		}
	}
	assert.Equal(t, 10, bDone)
}

func TestWorkerDropsExpired(t *testing.T) {
	f := newFixture(t)
	id := f.newCheck(t, 5, true)
	m, err := f.st.Get(f.ctx, id)
	require.NoError(t, err)
	f.clk.Set(m.ExpiresAt.Add(time.Second))

	rec := &recorder{}
	w := f.worker("w1", 8)
	w.runItem = rec.run
	start(t, w)

	// Every entry is gone (acknowledged with the queue itself) and the check
	// left the active set.
	require.Eventually(t, func() bool {
		n, err := f.rdb.Exists(f.ctx, StreamKey(id)).Result()
		require.NoError(t, err)
		return n == 0 && !isActive(t, f, id)
	}, 10*time.Second, 10*time.Millisecond)
	assert.Empty(t, rec.Jobs())
}

func TestWorkerDropsOldRun(t *testing.T) {
	f := newFixture(t)
	id := f.newCheck(t, 2, true)
	// Finish run 1 without the worker, so its queue entries stay behind.
	order, err := f.rdb.LRange(f.ctx, "check:"+id.String()+":order", 0, -1).Result()
	require.NoError(t, err)
	for _, item := range order {
		ok, _, err := f.st.ApplyRow(f.ctx, id, 1, item, probe.StageDone, false, false, []byte(`{"type":"result"}`))
		require.NoError(t, err)
		require.True(t, ok)
	}
	require.Equal(t, store.StatusDone, f.status(t, id))
	_, err = f.st.Recheck(f.ctx, id)
	require.NoError(t, err)
	require.EqualValues(t, 4, queueLen(t, f, id))

	rec := &recorder{}
	w := f.worker("w1", 8)
	w.runItem = rec.run
	start(t, w)

	require.Eventually(t, func() bool {
		return f.status(t, id) == store.StatusDone && queueLen(t, f, id) == 0
	}, 10*time.Second, 10*time.Millisecond)
	jobs := rec.Jobs()
	require.Len(t, jobs, 2)
	for _, j := range jobs {
		assert.Equal(t, 2, j.Run)
	}
}

func TestReclaim(t *testing.T) {
	f := newFixture(t)
	id := f.newCheck(t, 1, true)
	// Consumer X takes the only entry and dies without acknowledging it.
	got, err := f.rdb.XReadGroup(f.ctx, &redis.XReadGroupArgs{
		Group: Group, Consumer: "X", Streams: []string{StreamKey(id), ">"}, Count: 1, Block: -1,
	}).Result()
	require.NoError(t, err)
	require.Len(t, got[0].Messages, 1)

	rec := &recorder{}
	w := f.worker("Y", 8)
	w.ReclaimIdle = 100 * time.Millisecond
	w.reclaimEvery = 50 * time.Millisecond
	w.runItem = rec.run
	start(t, w)

	require.Eventually(t, func() bool { return len(rec.Jobs()) == 1 }, 10*time.Second, 10*time.Millisecond)
	assert.Equal(t, store.StatusDone, f.status(t, id))
	jobs := rec.Jobs()
	require.Len(t, jobs, 1)
	assert.Equal(t, got[0].Messages[0].Values["item"], jobs[0].Item.ID)
	assert.Equal(t, "hunter2", jobs[0].Item.Proxy.Password, "the worker hands the pipeline decrypted credentials")
	require.Eventually(t, func() bool { return queueLen(t, f, id) == 0 }, 5*time.Second, 10*time.Millisecond)
}

func TestDoneEvent(t *testing.T) {
	f := newFixture(t)
	id := f.newCheck(t, 2, true)
	sub := f.rdb.Subscribe(f.ctx, store.EventsChannel(id))
	t.Cleanup(func() { _ = sub.Close() })
	_, err := sub.Receive(f.ctx)
	require.NoError(t, err)

	rec := &recorder{}
	w := f.worker("w1", 8)
	w.runItem = rec.run
	start(t, w)

	var lines []map[string]any
	timeout := time.After(10 * time.Second)
	ch := sub.Channel()
	for done := false; !done; {
		select {
		case msg := <-ch:
			assert.NotContains(t, msg.Payload, "hunter2")
			var v map[string]any
			require.NoError(t, json.Unmarshal([]byte(msg.Payload), &v))
			lines = append(lines, v)
			done = v["type"] == "done"
		case <-timeout:
			t.Fatalf("no done event; got %v", lines)
		}
	}
	// Items run concurrently, so progress lines may follow the done event.
	for collecting := true; collecting; {
		select {
		case msg := <-ch:
			var v map[string]any
			require.NoError(t, json.Unmarshal([]byte(msg.Payload), &v))
			lines = append(lines, v)
		case <-time.After(500 * time.Millisecond):
			collecting = false
		}
	}

	results, dones := 0, 0
	var progress []map[string]any
	for _, v := range lines {
		switch v["type"] {
		case "result":
			results++
		case "progress":
			progress = append(progress, v)
		case "done":
			dones++
		}
	}
	assert.Equal(t, 2, results, "each row is published once")
	assert.Equal(t, 1, dones)
	require.Len(t, progress, 2, "one progress line per stored row")
	assert.Contains(t, progress, map[string]any{"type": "progress", "total": 2.0, "checked": 2.0, "alive": 2.0, "rated": 0.0})
	assert.False(t, isActive(t, f, id))
}

func TestShutdownLeavesUnfinishedForReclaim(t *testing.T) {
	f := newFixture(t)
	id := f.newCheck(t, 1, true)
	started := make(chan struct{})
	w := f.worker("w1", 8)
	w.runItem = func(ctx context.Context, _ probe.Job, _ func(probe.Row) error) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	stop := start(t, w)
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("item never started")
	}
	require.NoError(t, stop())

	pending, err := f.rdb.XPending(f.ctx, StreamKey(id), Group).Result()
	require.NoError(t, err)
	assert.EqualValues(t, 1, pending.Count)
	assert.EqualValues(t, 1, queueLen(t, f, id))
}

func TestSlots(t *testing.T) {
	s := NewSlots(3, 2)
	ctx := context.Background()
	r1, err := s.Acquire(ctx, "a", 1)
	require.NoError(t, err)
	r2, err := s.Acquire(ctx, "a", 1)
	require.NoError(t, err)
	assert.Equal(t, 1, s.Free())

	// Check a is at its own cap.
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	_, err = s.Acquire(short, "a", 1)
	cancel()
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Equal(t, 1, s.Free(), "a failed acquire holds nothing")

	// Another check still gets the last global slot, then the node is full.
	r3, err := s.Acquire(ctx, "b", 1)
	require.NoError(t, err)
	assert.Equal(t, 0, s.Free())
	short, cancel = context.WithTimeout(ctx, 50*time.Millisecond)
	_, err = s.Acquire(short, "c", 1)
	cancel()
	require.ErrorIs(t, err, context.DeadlineExceeded)

	r1()
	r1() // a second release is harmless
	r2()
	r3()
	assert.Equal(t, 3, s.Free())
	assert.Empty(t, s.perCheck, "idle checks leave no semaphore behind")
}

func TestWorkerSurvivesPanickingItem(t *testing.T) {
	f := newFixture(t)
	id := f.newCheck(t, 3, true)
	var logs strings.Builder
	var logMu sync.Mutex
	w := f.worker("w1", 8)
	w.Log = slog.New(slog.NewTextHandler(writerFunc(func(p []byte) (int, error) {
		logMu.Lock()
		defer logMu.Unlock()
		return logs.Write(p)
	}), nil))
	var calls sync.Map
	before := testutil.ToFloat64(metrics.ItemPanics)
	w.runItem = func(_ context.Context, j probe.Job, emit func(probe.Row) error) error {
		calls.Store(j.Item.ID, true)
		row := probe.Row{Type: "result", ID: j.Item.ID, Run: j.Run, Proxy: j.Item.Proxy.HostPort(), Protocols: map[string]probe.ProtocolOut{}}
		switch j.Item.Proxy.Host {
		case "10.0.0.0":
			panic("boom " + j.Item.Proxy.Password)
		case "10.0.0.1":
			// A partial row first, then the panic.
			row.Stage, row.Alive = probe.StageProtocols, true
			if err := emit(row); err != nil {
				return err
			}
			panic("boom")
		}
		row.Stage, row.Alive = probe.StageDone, true
		return emit(row)
	}
	start(t, w)

	require.Eventually(t, func() bool { return f.status(t, id) == store.StatusDone }, 10*time.Second, 20*time.Millisecond,
		"a panicking item is finished, so the check still completes")
	require.Eventually(t, func() bool { return queueLen(t, f, id) == 0 }, 5*time.Second, 10*time.Millisecond,
		"a panicking item is acknowledged, not left for reclaim")
	assert.InDelta(t, 2, testutil.ToFloat64(metrics.ItemPanics)-before, 0)

	_, rows, err := f.st.Rows(f.ctx, id)
	require.NoError(t, err)
	byProxy := map[string]probe.Row{}
	for _, raw := range rows {
		var r probe.Row
		require.NoError(t, json.Unmarshal(raw, &r))
		byProxy[r.Proxy] = r
	}
	require.Len(t, byProxy, 3)
	dead := byProxy["10.0.0.0:1080"]
	assert.Equal(t, probe.StageDone, dead.Stage)
	assert.False(t, dead.Alive)
	partial := byProxy["10.0.0.1:1080"]
	assert.Equal(t, probe.StageDone, partial.Stage)
	assert.True(t, partial.Alive, "the last emitted row is kept")
	assert.Nil(t, partial.Score)

	logMu.Lock()
	defer logMu.Unlock()
	assert.Contains(t, logs.String(), "queue: item panicked")
	assert.NotContains(t, logs.String(), "hunter2", "the panic value may hold credentials and is not logged")
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
