package queue

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"runtime/debug"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"proxyprobe/internal/metrics"
	"proxyprobe/internal/probe"
	"proxyprobe/internal/rating"
	"proxyprobe/internal/store"
	"proxyprobe/internal/store/pg"
)

// defaultReclaimIdle applies when Worker.ReclaimIdle is not set.
const defaultReclaimIdle = 5 * time.Minute

// ackTimeout bounds the Redis calls that settle an entry; they run even
// while the worker shuts down, so a finished item is not probed again.
const ackTimeout = 5 * time.Second

// Worker pulls queued items, runs them through the probe pipeline and stores
// the rows.
type Worker struct {
	RDB      *redis.Client
	Store    *store.Store
	Env      *probe.Env
	Intel    probe.Intel
	Services *pg.Services // nil means no service catalogue
	Throttle probe.Throttle
	Slots    *Slots
	// Consumer is this worker's name in the consumer group; unique per process.
	Consumer string
	// ReclaimIdle is how long an entry stays unacknowledged with another
	// consumer before this worker takes it over.
	ReclaimIdle time.Duration
	Log         *slog.Logger

	// runItem runs one job; it defaults to the probe pipeline and is replaced
	// in tests.
	runItem func(ctx context.Context, j probe.Job, emit func(probe.Row) error) error
	// reclaimEvery is how often stuck entries are reclaimed.
	reclaimEvery time.Duration
}

// Run serves the active checks until ctx ends. On shutdown it stops pulling,
// cancels the items in flight and waits for them; their entries stay
// unacknowledged so another worker reclaims them.
func (w *Worker) Run(ctx context.Context) error {
	if w.RDB == nil || w.Store == nil || w.Slots == nil || w.Consumer == "" {
		return errors.New("queue: worker needs RDB, Store, Slots and Consumer")
	}
	if w.runItem == nil {
		if w.Env == nil {
			return errors.New("queue: worker needs Env")
		}
		w.runItem = w.runPipeline
	}
	if w.Log == nil {
		w.Log = slog.Default()
	}
	if w.ReclaimIdle <= 0 {
		w.ReclaimIdle = defaultReclaimIdle
	}
	if w.reclaimEvery <= 0 {
		w.reclaimEvery = defaultReclaimEvery
	}
	newDispatcher(w).loop(ctx)
	return nil
}

// runPipeline runs j through the probe pipeline with every probe holding one
// of the check's slots.
func (w *Worker) runPipeline(ctx context.Context, j probe.Job, emit func(probe.Row) error) error {
	env := *w.Env
	env.Acquire = func(ctx context.Context) (func(), error) {
		return w.Slots.Acquire(ctx, j.CheckID, 1)
	}
	return env.Run(ctx, j, w.Intel, w.Throttle, emit)
}

// progressLine is the progress event published after each stored row.
type progressLine struct {
	Type    string `json:"type"`
	Total   int    `json:"total"`
	Checked int    `json:"checked"`
	Alive   int    `json:"alive"`
	Rated   int    `json:"rated"`
}

// handle processes one queue entry. Entries of a check that has expired or
// is gone, of an older run, or that are malformed are acknowledged without
// probing. An entry whose item fails for any other reason stays
// unacknowledged for reclaim.
func (w *Worker) handle(ctx context.Context, id uuid.UUID, m redis.XMessage) {
	itemID, _ := m.Values["item"].(string)
	runStr, _ := m.Values["run"].(string)
	run, err := strconv.Atoi(runStr)
	if itemID == "" || err != nil {
		w.Log.Warn("queue: malformed entry dropped", "check", id, "entry", m.ID)
		w.ack(ctx, id, m.ID)
		return
	}

	meta, err := w.Store.Get(ctx, id)
	if gone(err) {
		w.ack(ctx, id, m.ID)
		w.retire(ctx, id)
		return
	}
	if err != nil {
		w.logErr(ctx, "queue: load check", id, err)
		return
	}
	if meta.Run != run || meta.Status != store.StatusRunning {
		w.ack(ctx, id, m.ID)
		return
	}
	item, err := w.Store.Item(ctx, id, itemID)
	if gone(err) {
		// Either the check or only this item is missing; the entry is dead.
		w.ack(ctx, id, m.ID)
		if _, gerr := w.Store.Get(ctx, id); gone(gerr) {
			w.retire(ctx, id)
		}
		return
	}
	if err != nil {
		w.logErr(ctx, "queue: load item", id, err)
		return
	}
	var services []pg.ServiceTarget
	if w.Services != nil && (meta.Mode == rating.Full || meta.Mode == rating.Custom) {
		if services, err = w.Services.Enabled(ctx); err != nil {
			w.logErr(ctx, "queue: load services", id, err)
			return
		}
	}

	job := probe.Job{CheckID: id.String(), Run: run, Item: item, Settings: meta.Settings, Services: services}
	// The check's expiry ends its items too: rows after it would be dropped.
	ictx, cancel := context.WithDeadline(ctx, meta.ExpiresAt)
	defer cancel()
	var last *probe.Row
	err = w.runGuarded(ictx, job, func(r probe.Row) error {
		if err := w.store(ictx, id, run, itemID, r); err != nil {
			return err
		}
		last = &r
		return nil
	})
	switch {
	case err == nil:
		w.ack(ctx, id, m.ID)
	case errors.Is(err, errItemPanicked):
		// Running the item again would most likely panic again, on every
		// worker that reclaims it; finish it as failed instead.
		w.finishPanicked(ctx, id, job, last)
		w.ack(ctx, id, m.ID)
	case ctx.Err() != nil:
		// Shutting down: leave the entry for reclaim.
	case ictx.Err() != nil:
		if _, gerr := w.Store.Get(ctx, id); gone(gerr) {
			w.ack(ctx, id, m.ID)
			w.retire(ctx, id)
			return
		}
		w.logErr(ctx, "queue: item ran out of time", id, err)
	default:
		w.logErr(ctx, "queue: run item", id, err)
	}
}

// errItemPanicked reports that running an item panicked.
var errItemPanicked = errors.New("queue: item panicked")

// runGuarded runs one item and turns a panic in it into errItemPanicked, so
// one bad item cannot crash the worker. Neither the panic value nor the item
// is logged, since either may carry the proxy's credentials; the stack holds
// only code locations and raw words.
func (w *Worker) runGuarded(ctx context.Context, j probe.Job, emit func(probe.Row) error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			metrics.ItemPanics.Inc()
			w.Log.Error("queue: item panicked", "check", j.CheckID, "run", j.Run, "stack", string(debug.Stack()))
			err = errItemPanicked
		}
	}()
	return w.runItem(ctx, j, emit)
}

// finishPanicked stores a final row for an item whose processing panicked:
// the last row it emitted, if any, marked done without a rating, or else a
// dead row with no protocol results. The check can then still finish.
func (w *Worker) finishPanicked(ctx context.Context, id uuid.UUID, j probe.Job, last *probe.Row) {
	row := probe.Row{
		Type: "result", ID: j.Item.ID, Run: j.Run, Proxy: j.Item.Proxy.HostPort(),
		Protocols: map[string]probe.ProtocolOut{},
	}
	if last != nil {
		row = *last
		row.Score, row.ScoreBreakdown = nil, nil
	}
	row.Stage = probe.StageDone
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ackTimeout)
	defer cancel()
	if err := w.store(sctx, id, j.Run, j.Item.ID, row); err != nil {
		w.logErr(ctx, "queue: store row of panicked item", id, err)
	}
}

// store saves a row through the store, which publishes it, then publishes
// the check's progress. A row the store drops publishes nothing.
func (w *Worker) store(ctx context.Context, id uuid.UUID, run int, itemID string, r probe.Row) error {
	js, err := json.Marshal(r)
	if err != nil {
		return err
	}
	ok, meta, err := w.Store.ApplyRow(ctx, id, run, itemID, r.Stage, r.Alive, r.Score != nil, js)
	if err != nil || !ok {
		return err
	}
	if r.Stage == probe.StageDone {
		observe(r)
	}
	line, err := json.Marshal(progressLine{
		Type: "progress", Total: meta.Total, Checked: meta.Checked, Alive: meta.Alive, Rated: meta.Rated,
	})
	if err != nil {
		return err
	}
	// The row is stored, so a lost progress line is not worth probing the
	// item again; the next line or a stream replay carries the counters.
	if err := w.RDB.Publish(ctx, store.EventsChannel(id), line).Err(); err != nil {
		w.logErr(ctx, "queue: publish progress", id, err)
	}
	return nil
}

// observe records a final row's probes in the metrics.
func observe(r probe.Row) {
	for name, p := range r.Protocols {
		result := "ok"
		if !p.OK {
			result = "fail"
			if p.Error != nil && p.Error.Code != "" {
				result = p.Error.Code
			}
		} else {
			metrics.ProbeLatency.Observe(float64(p.LatencyMs) / 1000)
		}
		metrics.ProbesTotal.WithLabelValues(name, result).Inc()
	}
	if r.Services != nil {
		for _, s := range r.Services.Items {
			result := "fail"
			if s.OK {
				result = "ok"
			}
			metrics.ServiceProbesTotal.WithLabelValues(s.Code, result).Inc()
		}
	}
}

// gone reports whether err says the check has expired or no longer exists.
func gone(err error) bool {
	return errors.Is(err, store.ErrExpired) || errors.Is(err, store.ErrNotFound)
}

// queueGone handles a check whose stream no longer exists: once the check is
// expired or gone, it leaves the active set.
func (w *Worker) queueGone(ctx context.Context, id uuid.UUID) {
	if _, err := w.Store.Get(ctx, id); gone(err) {
		w.retire(ctx, id)
		return
	}
	if ctx.Err() == nil {
		w.Log.Warn("queue: active check has no queue", "check", id)
	}
}

// ack acknowledges an entry and deletes it, so the stream length is the
// number of items still to finish.
func (w *Worker) ack(ctx context.Context, id uuid.UUID, entry string) {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), ackTimeout)
	defer cancel()
	key := StreamKey(id)
	_, err := w.RDB.TxPipelined(c, func(p redis.Pipeliner) error {
		p.XAck(c, key, Group, entry)
		p.XDel(c, key, entry)
		return nil
	})
	if err != nil {
		w.Log.Warn("queue: ack", "check", id, "entry", entry, "err", err)
	}
}

// retire removes an expired or vanished check from the active set and drops
// its queue, which acknowledges every entry left in it at once.
func (w *Worker) retire(ctx context.Context, id uuid.UUID) {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), ackTimeout)
	defer cancel()
	_, err := w.RDB.TxPipelined(c, func(p redis.Pipeliner) error {
		p.SRem(c, store.ActiveKey, id.String())
		p.Del(c, StreamKey(id))
		return nil
	})
	if err != nil {
		w.Log.Warn("queue: retire check", "check", id, "err", err)
	}
}

// logErr logs a failure unless the worker is shutting down.
func (w *Worker) logErr(ctx context.Context, msg string, id uuid.UUID, err error) {
	if ctx.Err() == nil {
		w.Log.Warn(msg, "check", id, "err", err)
	}
}
