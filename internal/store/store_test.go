package store_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/parse"
	"proxyprobe/internal/rating"
	"proxyprobe/internal/secret"
	"proxyprobe/internal/store"
	"proxyprobe/internal/testutil/redistest"
)

// clock is a settable time source shared with the store under test. It starts
// at the real time because Redis applies key expiry with its own clock.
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

type enqueueCall struct {
	id      uuid.UUID
	run     int
	itemIDs []string
}

type recorder struct {
	mu    sync.Mutex
	calls []enqueueCall
	fail  int // number of upcoming calls that fail without recording
}

func (r *recorder) FailNext(n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fail = n
}

func (r *recorder) Enqueue(_ context.Context, id uuid.UUID, run int, itemIDs []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fail > 0 {
		r.fail--
		return errors.New("queue unavailable")
	}
	r.calls = append(r.calls, enqueueCall{id: id, run: run, itemIDs: append([]string(nil), itemIDs...)})
	return nil
}

func (r *recorder) Calls() []enqueueCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]enqueueCall(nil), r.calls...)
}

type fixture struct {
	rdb   *redis.Client
	st    *store.Store
	clk   *clock
	enq   *recorder
	box   *secret.Box
	ctx   context.Context
	start time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	rdb := redistest.Start(t)
	box, err := secret.New(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	require.NoError(t, err)
	st := store.New(rdb, box)
	now := time.Now().UTC().Truncate(time.Millisecond)
	clk := &clock{t: now}
	st.SetNow(clk.Now)
	enq := &recorder{}
	st.SetEnqueuer(enq.Enqueue)
	return &fixture{rdb: rdb, st: st, clk: clk, enq: enq, box: box, ctx: context.Background(), start: now}
}

func settings() store.Settings {
	return store.Settings{
		Mode:         rating.Full,
		Services:     []string{"google", "instagram"},
		TimeoutSec:   10,
		UseHTTP2:     true,
		Publish:      false,
		Source:       "paste",
		Locale:       "en",
		ClientIPHash: "abc123",
	}
}

func proxies(n, offset int) []parse.Proxy {
	out := make([]parse.Proxy, n)
	for i := range n {
		k := i + offset
		out[i] = parse.Proxy{Scheme: "socks5", Host: fmt.Sprintf("10.%d.%d.%d", (k>>16)&0xff, (k>>8)&0xff, k&0xff), Port: 1080}
	}
	return out
}

func newID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	require.NoError(t, err)
	return id
}

func allKeys(t *testing.T, f *fixture, id uuid.UUID) []string {
	t.Helper()
	keys, err := f.rdb.Keys(f.ctx, "check:"+id.String()+"*").Result()
	require.NoError(t, err)
	return keys
}

func TestCreateThenGet(t *testing.T) {
	f := newFixture(t)
	id := newID(t)
	m, res, err := f.st.Create(f.ctx, id, settings(), proxies(3, 0), 2, 1)
	require.NoError(t, err)
	assert.Equal(t, store.AddResult{Accepted: 3, Skipped: 2}, res)
	assert.Equal(t, "pending", m.Status)
	assert.Equal(t, f.start, m.CreatedAt)
	assert.Equal(t, f.start.Add(30*time.Minute), m.ExpiresAt)
	assert.Equal(t, store.TTL, m.ExpiresAt.Sub(m.CreatedAt))

	got, err := f.st.Get(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, id, got.ID)
	assert.Equal(t, settings(), got.Settings)
	assert.Equal(t, "pending", got.Status)
	assert.Equal(t, 1, got.Run)
	assert.Equal(t, 3, got.Total)
	assert.Equal(t, 2, got.Skipped)
	assert.Equal(t, 1, got.Invalid)
	assert.Zero(t, got.Checked)
	assert.True(t, got.StartedAt.IsZero())
	assert.Equal(t, m.CreatedAt, got.CreatedAt)
	assert.Equal(t, m.ExpiresAt, got.ExpiresAt)

	keys := allKeys(t, f, id)
	assert.ElementsMatch(t, []string{
		"check:" + id.String(),
		"check:" + id.String() + ":items",
		"check:" + id.String() + ":order",
		"check:" + id.String() + ":keys",
	}, keys)
	for _, k := range keys {
		ttl, err := f.rdb.PTTL(f.ctx, k).Result()
		require.NoError(t, err)
		assert.Greater(t, ttl, time.Duration(0), k)
		assert.LessOrEqual(t, ttl, 30*time.Minute, k)
	}
	ttl, err := f.rdb.TTL(f.ctx, "checkseen:"+id.String()).Result()
	require.NoError(t, err)
	assert.Greater(t, ttl, 30*time.Minute)
	assert.LessOrEqual(t, ttl, store.TombstoneTTL)
}

func TestCreateTwice(t *testing.T) {
	f := newFixture(t)
	id := newID(t)
	_, _, err := f.st.Create(f.ctx, id, settings(), proxies(1, 0), 0, 0)
	require.NoError(t, err)
	_, _, err = f.st.Create(f.ctx, id, settings(), proxies(1, 0), 0, 0)
	require.ErrorIs(t, err, store.ErrExists)

	require.NoError(t, f.rdb.Del(f.ctx, allKeys(t, f, id)...).Err())
	_, _, err = f.st.Create(f.ctx, id, settings(), proxies(1, 0), 0, 0)
	require.ErrorIs(t, err, store.ErrExists)
}

func TestAddDedupe(t *testing.T) {
	f := newFixture(t)
	id := newID(t)
	_, _, err := f.st.Create(f.ctx, id, settings(), proxies(5, 0), 0, 0)
	require.NoError(t, err)

	// Three already present, four new, one repeated inside the chunk.
	chunk := append(proxies(7, 2), proxies(1, 8)...)
	res, err := f.st.Add(f.ctx, id, chunk, 1, 2)
	require.NoError(t, err)
	assert.Equal(t, store.AddResult{Accepted: 4, Skipped: 1}, res)

	m, err := f.st.Get(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, 9, m.Total)
	assert.Equal(t, 1, m.Skipped)
	assert.Equal(t, 2, m.Invalid)
	n, err := f.rdb.HLen(f.ctx, "check:"+id.String()+":items").Result()
	require.NoError(t, err)
	assert.EqualValues(t, 9, n)
	n, err = f.rdb.LLen(f.ctx, "check:"+id.String()+":order").Result()
	require.NoError(t, err)
	assert.EqualValues(t, 9, n)

	// The same host with different credentials is a different proxy.
	withAuth := proxies(1, 0)
	withAuth[0].Username, withAuth[0].Password = "u", "p"
	res, err = f.st.Add(f.ctx, id, withAuth, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Accepted)

	_, err = f.st.Add(f.ctx, newID(t), proxies(1, 0), 0, 0)
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestAddAfterStart(t *testing.T) {
	f := newFixture(t)
	id := newID(t)
	_, _, err := f.st.Create(f.ctx, id, settings(), proxies(2, 0), 0, 0)
	require.NoError(t, err)
	_, err = f.st.Start(f.ctx, id)
	require.NoError(t, err)
	_, err = f.st.Add(f.ctx, id, proxies(2, 10), 0, 0)
	require.ErrorIs(t, err, store.ErrStarted)
	m, err := f.st.Get(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, 2, m.Total)
}

func TestStartNoItems(t *testing.T) {
	f := newFixture(t)
	id := newID(t)
	_, _, err := f.st.Create(f.ctx, id, settings(), nil, 0, 3)
	require.NoError(t, err)
	_, err = f.st.Start(f.ctx, id)
	require.ErrorIs(t, err, store.ErrNoItems)
	m, err := f.st.Get(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, "pending", m.Status)
	assert.Empty(t, f.enq.Calls())

	// Keys created by a later chunk still expire with the check.
	_, err = f.st.Add(f.ctx, id, proxies(1, 0), 0, 0)
	require.NoError(t, err)
	for _, k := range allKeys(t, f, id) {
		ttl, err := f.rdb.PTTL(f.ctx, k).Result()
		require.NoError(t, err)
		assert.Greater(t, ttl, time.Duration(0), k)
		assert.LessOrEqual(t, ttl, 30*time.Minute, k)
	}
}

func TestStartIdempotent(t *testing.T) {
	f := newFixture(t)
	id := newID(t)
	_, _, err := f.st.Create(f.ctx, id, settings(), proxies(3, 0), 0, 0)
	require.NoError(t, err)
	f.clk.Set(f.start.Add(time.Minute))
	m, err := f.st.Start(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, "running", m.Status)
	assert.Equal(t, f.start.Add(time.Minute), m.StartedAt)
	m2, err := f.st.Start(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, "running", m2.Status)

	calls := f.enq.Calls()
	require.Len(t, calls, 1)
	assert.Equal(t, id, calls[0].id)
	assert.Equal(t, 1, calls[0].run)
	assert.Len(t, calls[0].itemIDs, 3)

	_, err = f.st.Start(f.ctx, newID(t))
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestStartWithoutEnqueuer(t *testing.T) {
	f := newFixture(t)
	st := store.New(f.rdb, f.box)
	st.SetNow(f.clk.Now)
	id := newID(t)
	_, _, err := st.Create(f.ctx, id, settings(), proxies(1, 0), 0, 0)
	require.NoError(t, err)
	_, err = st.Start(f.ctx, id)
	require.Error(t, err)
	m, err := st.Get(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, "pending", m.Status)
}

// finishAll applies a done row for every item of the current run.
func finishAll(t *testing.T, f *fixture, id uuid.UUID, run int, itemIDs []string) store.Meta {
	t.Helper()
	var m store.Meta
	for _, it := range itemIDs {
		ok, mm, err := f.st.ApplyRow(f.ctx, id, run, it, "done", false, false, []byte(`{"id":"`+it+`"}`))
		require.NoError(t, err)
		require.True(t, ok)
		m = mm
	}
	return m
}

func TestStartDone(t *testing.T) {
	f := newFixture(t)
	id := newID(t)
	_, _, err := f.st.Create(f.ctx, id, settings(), proxies(2, 0), 0, 0)
	require.NoError(t, err)
	_, err = f.st.Start(f.ctx, id)
	require.NoError(t, err)
	m := finishAll(t, f, id, 1, f.enq.Calls()[0].itemIDs)
	require.Equal(t, "done", m.Status)
	_, err = f.st.Start(f.ctx, id)
	require.ErrorIs(t, err, store.ErrNotDone)
	assert.Len(t, f.enq.Calls(), 1)
}

func TestAddConcurrentCap(t *testing.T) {
	f := newFixture(t)

	run := func(id uuid.UUID, pool []parse.Proxy, step int) (accepted, skipped int) {
		var wg sync.WaitGroup
		var mu sync.Mutex
		errs := make(chan error, 8)
		for g := range 8 {
			chunk := make([]parse.Proxy, 5000)
			for j := range chunk {
				chunk[j] = pool[(g*step+j)%len(pool)]
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				res, err := f.st.Add(f.ctx, id, chunk, 0, 0)
				if err != nil {
					errs <- err
					return
				}
				mu.Lock()
				accepted += res.Accepted
				skipped += res.Skipped
				mu.Unlock()
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			require.NoError(t, err)
		}
		return accepted, skipped
	}

	// Overlapping chunks of a 22,500 pool cover it exactly once in total.
	id := newID(t)
	_, _, err := f.st.Create(f.ctx, id, settings(), nil, 0, 0)
	require.NoError(t, err)
	acc, skip := run(id, proxies(22500, 0), 2500)
	assert.Equal(t, 22500, acc)
	assert.Zero(t, skip)
	m, err := f.st.Get(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, 22500, m.Total)
	assert.Zero(t, m.Skipped)
	n, err := f.rdb.HLen(f.ctx, "check:"+id.String()+":items").Result()
	require.NoError(t, err)
	assert.EqualValues(t, 22500, n)

	// 40,000 distinct proxies stop at the cap; the rest are skipped.
	id2 := newID(t)
	_, _, err = f.st.Create(f.ctx, id2, settings(), nil, 0, 0)
	require.NoError(t, err)
	acc, skip = run(id2, proxies(40000, 100000), 5000)
	assert.Equal(t, parse.MaxProxies, acc)
	assert.Equal(t, 10000, skip)
	m, err = f.st.Get(f.ctx, id2)
	require.NoError(t, err)
	assert.Equal(t, 30000, m.Total)
	assert.Equal(t, 10000, m.Skipped)
	n, err = f.rdb.HLen(f.ctx, "check:"+id2.String()+":items").Result()
	require.NoError(t, err)
	assert.EqualValues(t, 30000, n)
	n, err = f.rdb.LLen(f.ctx, "check:"+id2.String()+":order").Result()
	require.NoError(t, err)
	assert.EqualValues(t, 30000, n)
}

func startedCheck(t *testing.T, f *fixture, n int) (uuid.UUID, []string) {
	t.Helper()
	id := newID(t)
	_, _, err := f.st.Create(f.ctx, id, settings(), proxies(n, 0), 0, 0)
	require.NoError(t, err)
	before := len(f.enq.Calls())
	_, err = f.st.Start(f.ctx, id)
	require.NoError(t, err)
	calls := f.enq.Calls()
	require.Len(t, calls, before+1)
	ids := calls[len(calls)-1].itemIDs
	require.Len(t, ids, n)
	return id, ids
}

func TestApplyRowCounters(t *testing.T) {
	f := newFixture(t)
	id, items := startedCheck(t, f, 3)
	require.NoError(t, f.rdb.SAdd(f.ctx, "checks:active", id.String()).Err())

	sub := f.rdb.Subscribe(f.ctx, store.EventsChannel(id))
	defer sub.Close()
	_, err := sub.Receive(f.ctx)
	require.NoError(t, err)

	// Alive item: a partial row, then the final row.
	ok, m, err := f.st.ApplyRow(f.ctx, id, 1, items[0], "protocols", true, false, []byte(`{"stage":"protocols"}`))
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, 1, m.Checked)
	assert.Equal(t, 1, m.Alive)
	assert.Zero(t, m.Finalized)
	ok, m, err = f.st.ApplyRow(f.ctx, id, 1, items[0], "done", true, true, []byte(`{"stage":"done","n":0}`))
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, 1, m.Checked)
	assert.Equal(t, 1, m.Alive)
	assert.Equal(t, 1, m.Finalized)
	assert.Equal(t, 1, m.Rated)

	// A redelivered row for a finished item changes nothing.
	ok, _, err = f.st.ApplyRow(f.ctx, id, 1, items[0], "done", true, true, []byte(`{"dup":true}`))
	require.NoError(t, err)
	assert.False(t, ok)

	// Dead item: only a final row.
	ok, m, err = f.st.ApplyRow(f.ctx, id, 1, items[1], "done", false, false, []byte(`{"stage":"done","n":1}`))
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, 2, m.Checked)
	assert.Equal(t, 1, m.Alive)
	assert.Equal(t, 2, m.Finalized)
	assert.Equal(t, 1, m.Rated)
	assert.Equal(t, "running", m.Status)

	ok, m, err = f.st.ApplyRow(f.ctx, id, 1, items[2], "done", true, false, []byte(`{"stage":"done","n":2}`))
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, 3, m.Checked)
	assert.Equal(t, 2, m.Alive)
	assert.Equal(t, 3, m.Finalized)
	assert.Equal(t, 1, m.Rated)
	assert.Equal(t, "done", m.Status)

	member, err := f.rdb.SIsMember(f.ctx, "checks:active", id.String()).Result()
	require.NoError(t, err)
	assert.False(t, member)

	var got []string
	ch := sub.Channel()
	timeout := time.After(5 * time.Second)
	for len(got) == 0 || got[len(got)-1] != `{"type":"done"}` {
		select {
		case msg := <-ch:
			got = append(got, msg.Payload)
		case <-timeout:
			t.Fatalf("no done event; got %v", got)
		}
	}
	// Rows are published before the done event that follows them.
	assert.Equal(t, []string{
		`{"stage":"protocols"}`, `{"stage":"done","n":0}`, `{"stage":"done","n":1}`,
		`{"stage":"done","n":2}`, `{"type":"done"}`,
	}, got)

	run, rows, err := f.st.Rows(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, 1, run)
	var rs []string
	for _, r := range rows {
		rs = append(rs, string(r))
	}
	assert.ElementsMatch(t, []string{`{"stage":"done","n":0}`, `{"stage":"done","n":1}`, `{"stage":"done","n":2}`}, rs)

	for _, k := range allKeys(t, f, id) {
		ttl, err := f.rdb.PTTL(f.ctx, k).Result()
		require.NoError(t, err)
		assert.Greater(t, ttl, time.Duration(0), k)
		assert.LessOrEqual(t, ttl, 30*time.Minute, k)
	}
}

func TestApplyRowStaleRun(t *testing.T) {
	f := newFixture(t)
	id, items := startedCheck(t, f, 2)
	before, err := f.st.Get(f.ctx, id)
	require.NoError(t, err)

	ok, _, err := f.st.ApplyRow(f.ctx, id, 0, items[0], "done", true, true, []byte(`{}`))
	require.NoError(t, err)
	assert.False(t, ok)
	ok, _, err = f.st.ApplyRow(f.ctx, id, 2, items[0], "done", true, true, []byte(`{}`))
	require.NoError(t, err)
	assert.False(t, ok)
	ok, _, err = f.st.ApplyRow(f.ctx, newID(t), 1, items[0], "done", true, true, []byte(`{}`))
	require.NoError(t, err)
	assert.False(t, ok)

	after, err := f.st.Get(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	_, rows, err := f.st.Rows(f.ctx, id)
	require.NoError(t, err)
	assert.Empty(t, rows)

	// Rows arriving after expiry are dropped too.
	f.clk.Set(before.ExpiresAt)
	ok, _, err = f.st.ApplyRow(f.ctx, id, 1, items[0], "done", true, true, []byte(`{}`))
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestRecheck(t *testing.T) {
	f := newFixture(t)
	id, items := startedCheck(t, f, 3)

	_, err := f.st.Recheck(f.ctx, id)
	require.ErrorIs(t, err, store.ErrNotDone)

	finishAll(t, f, id, 1, items)

	sub := f.rdb.Subscribe(f.ctx, store.EventsChannel(id))
	defer sub.Close()
	_, err = sub.Receive(f.ctx)
	require.NoError(t, err)

	m, err := f.st.Recheck(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, "running", m.Status)
	assert.Equal(t, 2, m.Run)
	assert.Equal(t, 3, m.Total)
	assert.Zero(t, m.Checked)
	assert.Zero(t, m.Alive)
	assert.Zero(t, m.Rated)
	assert.Zero(t, m.Finalized)

	select {
	case msg := <-sub.Channel():
		assert.JSONEq(t, `{"type":"reset","run":2}`, msg.Payload)
	case <-time.After(5 * time.Second):
		t.Fatal("no reset event")
	}

	run, rows, err := f.st.Rows(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, 2, run)
	assert.Empty(t, rows)

	calls := f.enq.Calls()
	require.Len(t, calls, 2)
	assert.Equal(t, 2, calls[1].run)
	assert.ElementsMatch(t, items, calls[1].itemIDs)

	// The new run counts afresh; rows from the old run are dropped.
	ok, _, err := f.st.ApplyRow(f.ctx, id, 1, items[0], "done", true, true, []byte(`{}`))
	require.NoError(t, err)
	assert.False(t, ok)
	ok, m, err = f.st.ApplyRow(f.ctx, id, 2, items[0], "done", true, true, []byte(`{"run":2}`))
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, 1, m.Checked)
	assert.Equal(t, 1, m.Finalized)

	_, err = f.st.Recheck(f.ctx, id)
	require.ErrorIs(t, err, store.ErrNotDone)

	// A recheck does not extend the expiry.
	got, err := f.st.Get(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, f.start.Add(store.TTL), got.ExpiresAt)
}

func TestGetExpired(t *testing.T) {
	f := newFixture(t)
	id := newID(t)
	m, _, err := f.st.Create(f.ctx, id, settings(), proxies(2, 0), 0, 0)
	require.NoError(t, err)

	f.clk.Set(m.ExpiresAt.Add(-time.Millisecond))
	_, err = f.st.Get(f.ctx, id)
	require.NoError(t, err)

	f.clk.Set(m.ExpiresAt)
	_, err = f.st.Get(f.ctx, id)
	require.ErrorIs(t, err, store.ErrExpired)
	_, err = f.st.Add(f.ctx, id, proxies(1, 50), 0, 0)
	require.ErrorIs(t, err, store.ErrExpired)
	_, err = f.st.Start(f.ctx, id)
	require.ErrorIs(t, err, store.ErrExpired)
	_, err = f.st.Recheck(f.ctx, id)
	require.ErrorIs(t, err, store.ErrExpired)
	_, _, err = f.st.Rows(f.ctx, id)
	require.ErrorIs(t, err, store.ErrExpired)

	require.NoError(t, f.rdb.Del(f.ctx, allKeys(t, f, id)...).Err())
	_, err = f.st.Get(f.ctx, id)
	require.ErrorIs(t, err, store.ErrExpired)
	_, err = f.st.Start(f.ctx, id)
	require.ErrorIs(t, err, store.ErrExpired)

	_, err = f.st.Get(f.ctx, newID(t))
	require.ErrorIs(t, err, store.ErrNotFound)
	_, _, err = f.st.Rows(f.ctx, newID(t))
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestNoPlaintextCredentials(t *testing.T) {
	f := newFixture(t)
	id := newID(t)
	p := parse.Proxy{Scheme: "http", Host: "1.2.3.4", Port: 80, Username: "u", Password: "hunter2"}
	_, _, err := f.st.Create(f.ctx, id, settings(), []parse.Proxy{p, proxies(1, 0)[0]}, 0, 0)
	require.NoError(t, err)
	_, err = f.st.Start(f.ctx, id)
	require.NoError(t, err)
	itemIDs := f.enq.Calls()[0].itemIDs
	require.Len(t, itemIDs, 2)
	// Simulate the worker's queue entry so the stream is part of the dump.
	require.NoError(t, f.rdb.XAdd(f.ctx, &redis.XAddArgs{
		Stream: "check:" + id.String() + ":queue",
		Values: map[string]any{"item": itemIDs[0], "run": 1},
	}).Err())

	var dump strings.Builder
	for _, k := range allKeys(t, f, id) {
		typ, err := f.rdb.Type(f.ctx, k).Result()
		require.NoError(t, err)
		switch typ {
		case "hash":
			v, err := f.rdb.HGetAll(f.ctx, k).Result()
			require.NoError(t, err)
			fmt.Fprint(&dump, v)
		case "set":
			v, err := f.rdb.SMembers(f.ctx, k).Result()
			require.NoError(t, err)
			fmt.Fprint(&dump, v)
		case "list":
			v, err := f.rdb.LRange(f.ctx, k, 0, -1).Result()
			require.NoError(t, err)
			fmt.Fprint(&dump, v)
		case "stream":
			v, err := f.rdb.XRange(f.ctx, k, "-", "+").Result()
			require.NoError(t, err)
			fmt.Fprint(&dump, v)
		default:
			t.Fatalf("unexpected key type %s for %s", typ, k)
		}
	}
	seen, err := f.rdb.Get(f.ctx, "checkseen:"+id.String()).Result()
	require.NoError(t, err)
	dump.WriteString(seen)

	out := dump.String()
	require.Contains(t, out, "1.2.3.4")
	assert.NotContains(t, out, "hunter2")
	assert.NotContains(t, out, "u:hunter2")

	var withAuth, without store.Item
	for _, it := range itemIDs {
		item, err := f.st.Item(f.ctx, id, it)
		require.NoError(t, err)
		assert.Equal(t, it, item.ID)
		if item.Proxy.HasAuth() {
			withAuth = item
		} else {
			without = item
		}
	}
	assert.Equal(t, p, withAuth.Proxy)
	assert.Equal(t, proxies(1, 0)[0], without.Proxy)

	raw, err := f.rdb.HGet(f.ctx, "check:"+id.String()+":items", withAuth.ID).Result()
	require.NoError(t, err)
	var stored map[string]any
	require.NoError(t, json.Unmarshal([]byte(raw), &stored))
	assert.Equal(t, "http", stored["scheme"])
	assert.Equal(t, "1.2.3.4", stored["host"])
	assert.EqualValues(t, 80, stored["port"])
	assert.NotEmpty(t, stored["cred"])
	raw, err = f.rdb.HGet(f.ctx, "check:"+id.String()+":items", without.ID).Result()
	require.NoError(t, err)
	assert.NotContains(t, raw, "cred")

	_, err = f.st.Item(f.ctx, id, "nope")
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestStartRetriesFailedEnqueue(t *testing.T) {
	f := newFixture(t)
	id := newID(t)
	_, _, err := f.st.Create(f.ctx, id, settings(), proxies(3, 0), 0, 0)
	require.NoError(t, err)

	f.enq.FailNext(1)
	_, err = f.st.Start(f.ctx, id)
	require.Error(t, err)
	assert.Empty(t, f.enq.Calls())

	m, err := f.st.Start(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, "running", m.Status)
	assert.Equal(t, 1, m.Run)
	calls := f.enq.Calls()
	require.Len(t, calls, 1)
	assert.Equal(t, 1, calls[0].run)
	assert.Len(t, calls[0].itemIDs, 3)

	// Once enqueued, starting again does nothing.
	_, err = f.st.Start(f.ctx, id)
	require.NoError(t, err)
	assert.Len(t, f.enq.Calls(), 1)
}

func TestRecheckRetriesFailedEnqueue(t *testing.T) {
	f := newFixture(t)
	id, items := startedCheck(t, f, 2)
	finishAll(t, f, id, 1, items)

	sub := f.rdb.Subscribe(f.ctx, store.EventsChannel(id))
	defer sub.Close()
	_, err := sub.Receive(f.ctx)
	require.NoError(t, err)

	f.enq.FailNext(1)
	_, err = f.st.Recheck(f.ctx, id)
	require.Error(t, err)
	require.Len(t, f.enq.Calls(), 1)

	// A row of the new run lands before the retry; the retry must keep it.
	ok, _, err := f.st.ApplyRow(f.ctx, id, 2, items[0], "protocols", true, false, []byte(`{"run":2}`))
	require.NoError(t, err)
	require.True(t, ok)

	m, err := f.st.Recheck(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, 2, m.Run)
	assert.Equal(t, "running", m.Status)
	assert.Equal(t, 1, m.Checked)
	calls := f.enq.Calls()
	require.Len(t, calls, 2)
	assert.Equal(t, 2, calls[1].run)
	assert.ElementsMatch(t, items, calls[1].itemIDs)

	run, rows, err := f.st.Rows(f.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, 2, run)
	require.Len(t, rows, 1)
	assert.JSONEq(t, `{"run":2}`, string(rows[0]))

	// Exactly one reset event was published, for run 2.
	select {
	case msg := <-sub.Channel():
		assert.JSONEq(t, `{"type":"reset","run":2}`, msg.Payload)
	case <-time.After(5 * time.Second):
		t.Fatal("no reset event")
	}
	select {
	case msg := <-sub.Channel():
		assert.NotContains(t, msg.Payload, "reset")
	case <-time.After(200 * time.Millisecond):
	}

	_, err = f.st.Recheck(f.ctx, id)
	require.ErrorIs(t, err, store.ErrNotDone)
	assert.Len(t, f.enq.Calls(), 2)
}

func TestSetTTLShortensNewChecks(t *testing.T) {
	f := newFixture(t)
	f.st.SetTTL(0) // non-positive keeps the default
	m, _, err := f.st.Create(f.ctx, newID(t), settings(), proxies(1, 0), 0, 0)
	require.NoError(t, err)
	assert.Equal(t, store.TTL, m.ExpiresAt.Sub(m.CreatedAt))

	f.st.SetTTL(5 * time.Second)
	m, _, err = f.st.Create(f.ctx, newID(t), settings(), proxies(1, 0), 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 5*time.Second, m.ExpiresAt.Sub(m.CreatedAt))
}
