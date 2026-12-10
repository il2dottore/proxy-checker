package queue

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/semaphore"

	"proxyprobe/internal/metrics"
	"proxyprobe/internal/store"
)

// Dispatch tuning.
const (
	// passHeadroom is the number of free global slots a pass needs before it
	// pulls another item: one item probes up to four protocols at once.
	passHeadroom = 4
	// idleWait is how long the dispatcher sleeps after a pass found nothing.
	idleWait = 50 * time.Millisecond
	// defaultReclaimEvery is how often stuck entries are reclaimed.
	defaultReclaimEvery = 30 * time.Second
)

// Slots bounds concurrent probes on this node, overall and per check, with
// weighted semaphores. A check alone may use every global slot up to its own
// cap; several checks share the global slots.
type Slots struct {
	global      *semaphore.Weighted
	capacity    int64
	perCheckCap int64
	inUse       atomic.Int64

	mu       sync.Mutex
	perCheck map[string]*checkSem
}

type checkSem struct {
	sem  *semaphore.Weighted
	refs int
}

// NewSlots returns Slots with global slots in total and at most perCheck for
// any one check. Values below 1 are raised to 1.
func NewSlots(global, perCheck int) *Slots {
	global, perCheck = max(global, 1), max(perCheck, 1)
	return &Slots{
		global:      semaphore.NewWeighted(int64(global)),
		capacity:    int64(global),
		perCheckCap: int64(perCheck),
		perCheck:    map[string]*checkSem{},
	}
}

// Acquire takes n slots for checkID, waiting until both the check's and the
// node's semaphores have room or ctx ends. The returned release gives them
// back; calling it more than once is harmless. On error nothing is held.
func (s *Slots) Acquire(ctx context.Context, checkID string, n int64) (func(), error) {
	if n < 1 || n > s.capacity || n > s.perCheckCap {
		return nil, fmt.Errorf("queue: cannot acquire %d slots", n)
	}
	cs := s.ref(checkID)
	// The check's own cap first, so a check at its cap waits without holding
	// global slots other checks could use.
	if err := cs.sem.Acquire(ctx, n); err != nil {
		s.unref(checkID)
		return nil, err
	}
	if err := s.global.Acquire(ctx, n); err != nil {
		cs.sem.Release(n)
		s.unref(checkID)
		return nil, err
	}
	s.inUse.Add(n)
	var once sync.Once
	return func() {
		once.Do(func() {
			s.inUse.Add(-n)
			s.global.Release(n)
			cs.sem.Release(n)
			s.unref(checkID)
		})
	}, nil
}

// Free is the number of global slots not held right now.
func (s *Slots) Free() int { return int(s.capacity - s.inUse.Load()) }

// Capacity is the number of global slots.
func (s *Slots) Capacity() int { return int(s.capacity) }

func (s *Slots) ref(checkID string) *checkSem {
	s.mu.Lock()
	defer s.mu.Unlock()
	cs := s.perCheck[checkID]
	if cs == nil {
		cs = &checkSem{sem: semaphore.NewWeighted(s.perCheckCap)}
		s.perCheck[checkID] = cs
	}
	cs.refs++
	return cs
}

// unref drops a reference and forgets the check's semaphore once nothing
// holds or waits on it.
func (s *Slots) unref(checkID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cs := s.perCheck[checkID]
	if cs == nil {
		return
	}
	if cs.refs--; cs.refs == 0 {
		delete(s.perCheck, checkID)
	}
}

// dispatcher pulls entries and hands them to item goroutines. It bounds the
// items in flight to the number of global slots: every item needs at least
// one slot to make progress, so pulling more would only park entries here
// that another worker could be serving.
type dispatcher struct {
	w     *Worker
	items chan struct{} // one token per item in flight
	freed chan struct{} // signalled when an item finishes
	wg    sync.WaitGroup

	mu       sync.Mutex
	inflight map[string]map[string]struct{} // stream key -> entry ids being processed here
}

func newDispatcher(w *Worker) *dispatcher {
	return &dispatcher{
		w:        w,
		items:    make(chan struct{}, w.Slots.Capacity()),
		freed:    make(chan struct{}, 1),
		inflight: map[string]map[string]struct{}{},
	}
}

// room reports whether another item may be pulled now.
func (d *dispatcher) room() bool {
	return len(d.items) < cap(d.items) && d.w.Slots.Free() >= min(passHeadroom, d.w.Slots.Capacity())
}

// loop runs passes until ctx ends, then waits for the items in flight.
func (d *dispatcher) loop(ctx context.Context) {
	defer d.wg.Wait()
	nextReclaim := time.Now()
	for pass := 0; ctx.Err() == nil; pass++ {
		if !time.Now().Before(nextReclaim) {
			d.reclaim(ctx)
			nextReclaim = time.Now().Add(d.w.reclaimEvery)
		}
		if d.pass(ctx, pass) {
			continue
		}
		t := time.NewTimer(idleWait)
		select {
		case <-ctx.Done():
		case <-d.freed:
		case <-t.C:
		}
		t.Stop()
	}
}

// activeChecks returns the active check ids in a stable order; ids that do
// not parse are removed from the set.
func (d *dispatcher) activeChecks(ctx context.Context) ([]uuid.UUID, error) {
	raw, err := d.w.RDB.SMembers(ctx, store.ActiveKey).Result()
	if err != nil {
		return nil, err
	}
	slices.Sort(raw)
	ids := make([]uuid.UUID, 0, len(raw))
	for _, s := range raw {
		id, err := uuid.Parse(s)
		if err != nil {
			_ = d.w.RDB.SRem(ctx, store.ActiveKey, s).Err()
			continue
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// pass takes at most one new entry from each active check, starting at a
// different check each time, and reports whether it dispatched anything. It
// stops early when there is no room for more items.
func (d *dispatcher) pass(ctx context.Context, n int) bool {
	ids, err := d.activeChecks(ctx)
	if err != nil {
		if ctx.Err() == nil {
			d.w.Log.Warn("queue: list active checks", "err", err)
		}
		return false
	}
	found := false
	for k := range ids {
		if !d.room() || ctx.Err() != nil {
			return found
		}
		id := ids[(n+k)%len(ids)]
		key := StreamKey(id)
		res, err := d.w.RDB.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group: Group, Consumer: d.w.Consumer, Streams: []string{key, ">"}, Count: 1, Block: -1,
		}).Result()
		switch {
		case errors.Is(err, redis.Nil):
			continue
		case isNoGroup(err):
			d.w.queueGone(ctx, id)
			continue
		case err != nil:
			if ctx.Err() == nil {
				d.w.Log.Warn("queue: read", "check", id, "err", err)
			}
			continue
		}
		for _, s := range res {
			for _, m := range s.Messages {
				d.dispatch(ctx, id, m)
				found = true
			}
		}
	}
	return found
}

// dispatch runs one entry in its own goroutine unless it is already being
// processed here.
func (d *dispatcher) dispatch(ctx context.Context, id uuid.UUID, m redis.XMessage) {
	key := StreamKey(id)
	d.mu.Lock()
	if _, busy := d.inflight[key][m.ID]; busy {
		d.mu.Unlock()
		return
	}
	if d.inflight[key] == nil {
		d.inflight[key] = map[string]struct{}{}
	}
	d.inflight[key][m.ID] = struct{}{}
	d.mu.Unlock()

	d.items <- struct{}{}
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		defer func() {
			d.mu.Lock()
			delete(d.inflight[key], m.ID)
			if len(d.inflight[key]) == 0 {
				delete(d.inflight, key)
			}
			d.mu.Unlock()
			<-d.items
			select {
			case d.freed <- struct{}{}:
			default:
			}
		}()
		d.w.handle(ctx, id, m)
	}()
}

// reclaim refreshes the idle time of the entries this worker is processing,
// takes over entries other consumers left idle for ReclaimIdle and updates
// the queue-depth gauge.
func (d *dispatcher) reclaim(ctx context.Context) {
	ids, err := d.activeChecks(ctx)
	if err != nil {
		if ctx.Err() == nil {
			d.w.Log.Warn("queue: list active checks", "err", err)
		}
		return
	}
	d.touch(ctx)
	var depth int64
	for _, id := range ids {
		key := StreamKey(id)
		n, err := d.w.RDB.XLen(ctx, key).Result()
		if err == nil {
			depth += n
		}
		start := "0-0"
		for d.room() && ctx.Err() == nil {
			msgs, next, err := d.w.RDB.XAutoClaim(ctx, &redis.XAutoClaimArgs{
				Stream: key, Group: Group, Consumer: d.w.Consumer,
				MinIdle: d.w.ReclaimIdle, Start: start, Count: int64(cap(d.items) - len(d.items)),
			}).Result()
			if isNoGroup(err) {
				d.w.queueGone(ctx, id)
				break
			}
			if err != nil {
				if ctx.Err() == nil {
					d.w.Log.Warn("queue: reclaim", "check", id, "err", err)
				}
				break
			}
			for _, m := range msgs {
				d.w.Log.Info("queue: reclaimed entry", "check", id, "entry", m.ID)
				d.dispatch(ctx, id, m)
			}
			if next == "0-0" || next == "" {
				break
			}
			start = next
		}
	}
	metrics.QueueDepth.Set(float64(depth))
}

// touch claims the entries in flight here to this consumer again, which
// resets their idle time so no other worker reclaims an item that is merely
// slow.
func (d *dispatcher) touch(ctx context.Context) {
	d.mu.Lock()
	batch := make(map[string][]string, len(d.inflight))
	for key, ids := range d.inflight {
		for id := range ids {
			batch[key] = append(batch[key], id)
		}
	}
	d.mu.Unlock()
	for key, ids := range batch {
		err := d.w.RDB.XClaimJustID(ctx, &redis.XClaimArgs{
			Stream: key, Group: Group, Consumer: d.w.Consumer, MinIdle: 0, Messages: ids,
		}).Err()
		if err != nil && !errors.Is(err, redis.Nil) && ctx.Err() == nil && !isNoGroup(err) {
			d.w.Log.Warn("queue: refresh in-flight entries", "err", err)
		}
	}
}

// isNoGroup reports a read on a stream or group that no longer exists, which
// happens once a check's queue has expired.
func isNoGroup(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), "NOGROUP")
}
