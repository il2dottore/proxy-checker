package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"proxyprobe/internal/httpapi/gen"
	"proxyprobe/internal/metrics"
	"proxyprobe/internal/store"
)

const (
	// streamBuffer is how many events may wait for a slow client before
	// the subscription starts to block.
	streamBuffer = 1024
	// drainBatch bounds how many waiting events are written between flushes.
	drainBatch = 256
	// replayChunk is how many stored rows are written per flush, each chunk
	// with its own write deadline, so a large replay to a slow client is
	// bounded by the client's progress rather than by its total size.
	replayChunk = 128
)

var (
	heartbeatLine = []byte(`{"type":"heartbeat"}`)
	doneLine      = []byte(`{"type":"done"}`)
)

// lineWriter writes NDJSON lines and remembers the first write error, after
// which the client is gone and the stream ends.
type lineWriter struct {
	w       io.Writer
	rc      *http.ResponseController
	timeout time.Duration
	err     error
}

// arm gives the next batch of writes the write timeout to complete.
func (l *lineWriter) arm() {
	// Not every ResponseWriter supports deadlines; the stream works without.
	_ = l.rc.SetWriteDeadline(time.Now().Add(l.timeout))
}

func (l *lineWriter) line(b []byte) {
	if l.err != nil {
		return
	}
	if _, l.err = l.w.Write(b); l.err == nil {
		_, l.err = l.w.Write([]byte{'\n'})
	}
}

func (l *lineWriter) progress(m store.Meta) {
	b, _ := json.Marshal(gen.ProgressLine{Type: gen.Progress, Total: m.Total, Checked: m.Checked, Alive: m.Alive, Rated: m.Rated})
	l.line(b)
}

// rows writes stored rows in flushed chunks, re-arming the deadline per chunk.
func (l *lineWriter) rows(rows [][]byte) {
	for i, row := range rows {
		if i > 0 && i%replayChunk == 0 {
			l.flush()
			l.arm()
		}
		l.line(row)
	}
}

func (l *lineWriter) flush() {
	if l.err == nil {
		l.err = l.rc.Flush()
	}
}

// StreamCheck follows a check's results as NDJSON.
//
// It subscribes to the check's events before reading anything, so nothing
// stored after the reads can be missed; a row stored in between may arrive
// twice, which clients absorb because a row replaces the one with its id.
// The metadata is read before the rows, so a check already done on open has
// all its rows in the replay.
func (s *server) StreamCheck(w http.ResponseWriter, r *http.Request, id gen.CheckId) {
	if err := checkID(id); err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := r.Context()
	sub := s.d.RDB.Subscribe(ctx, store.EventsChannel(id))
	defer func() { _ = sub.Close() }()
	if err := awaitSubscribed(ctx, sub); err != nil {
		s.fail(w, r, err)
		return
	}
	meta, err := s.d.Store.Get(ctx, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	run, rows, err := s.d.Store.Rows(ctx, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if run != meta.Run {
		// A recheck happened between the two reads; describe the new run.
		if meta, err = s.d.Store.Get(ctx, id); err != nil {
			s.fail(w, r, err)
			return
		}
	}

	h := w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	metrics.OpenStreams.Inc()
	defer metrics.OpenStreams.Dec()

	lw := &lineWriter{w: w, rc: http.NewResponseController(w), timeout: s.d.StreamWriteTimeout}
	lw.arm()
	// A pending check has nothing to report until it starts.
	if meta.Status != store.StatusPending {
		lw.progress(meta)
	}
	lw.rows(rows)
	if meta.Status == store.StatusDone && meta.Run == run {
		s.finish(ctx, lw, id, run)
		return
	}
	lw.flush()
	s.follow(ctx, lw, sub, id, run, meta.ExpiresAt)
}

// awaitSubscribed waits for the server to confirm the subscription.
func awaitSubscribed(ctx context.Context, sub *redis.PubSub) error {
	v, err := sub.Receive(ctx)
	if err != nil {
		return err
	}
	if _, ok := v.(*redis.Subscription); !ok {
		return errors.New("httpapi: unexpected reply to subscribe")
	}
	return nil
}

// follow forwards live events until the run is done, the check expires,
// the client leaves or the server stops.
func (s *server) follow(ctx context.Context, lw *lineWriter, sub *redis.PubSub, id uuid.UUID, run int, expiresAt time.Time) {
	hb := time.NewTicker(s.d.Heartbeat)
	defer hb.Stop()
	expiry := time.NewTimer(time.Until(expiresAt))
	defer expiry.Stop()
	msgs := sub.Channel(redis.WithChannelSize(streamBuffer))
	doneSeen := false

	for lw.err == nil {
		select {
		case <-ctx.Done():
			return
		case <-s.d.Stop:
			return
		case <-expiry.C:
			return
		case <-hb.C:
			lw.arm()
			end, err := s.checkDone(ctx, id, run, &doneSeen)
			if err != nil {
				return
			}
			if end {
				s.recoverDone(ctx, lw, id, run)
				return
			}
			lw.line(heartbeatLine)
			lw.flush()
		case m, ok := <-msgs:
			if !ok {
				return
			}
			lw.arm()
			done := forward(lw, m.Payload, &run)
			// Write whatever else is already waiting before one flush.
			for i := 0; !done && i < drainBatch; i++ {
				select {
				case m, ok = <-msgs:
				default:
					ok = false
				}
				if !ok {
					break
				}
				done = forward(lw, m.Payload, &run)
			}
			if done {
				s.finish(ctx, lw, id, run)
				return
			}
			lw.flush()
		}
	}
}

// checkDone guards against a lost done event: Pub/Sub delivers at most
// once, and without done the stream would send heartbeats until expiry. It
// reports true once the store shows the run done on two consecutive
// heartbeats; the gap lets a done event that is merely in flight arrive and
// end the stream the usual way. An error means the check expired or is gone.
func (s *server) checkDone(ctx context.Context, id uuid.UUID, run int, seen *bool) (bool, error) {
	m, err := s.d.Store.Get(ctx, id)
	if errors.Is(err, store.ErrExpired) || errors.Is(err, store.ErrNotFound) {
		return false, err
	}
	if err != nil {
		return false, nil // a passing backend error; try again next beat
	}
	done := m.Status == store.StatusDone && m.Run == run
	end := done && *seen
	*seen = done
	return end, nil
}

// recoverDone ends a run whose done event was lost. Rows published with it
// may have been lost too, so the run's stored rows are sent again; clients
// replace rows by id, so repeats are harmless.
func (s *server) recoverDone(ctx context.Context, lw *lineWriter, id uuid.UUID, run int) {
	if r, rows, err := s.d.Store.Rows(ctx, id); err == nil && r == run {
		lw.rows(rows)
		lw.flush()
		lw.arm()
	}
	s.finish(ctx, lw, id, run)
}

// event is the part of a published line the stream inspects.
type event struct {
	Type string `json:"type"`
	Run  *int   `json:"run"`
}

// forward writes one published line and reports whether it was the done
// event, which is not written here. Results of an older run are dropped; a
// reset moves the stream to the new run.
func forward(lw *lineWriter, payload string, run *int) bool {
	var ev event
	if json.Unmarshal([]byte(payload), &ev) != nil {
		return false
	}
	switch ev.Type {
	case "done":
		return true
	case "result":
		if ev.Run != nil {
			if *ev.Run < *run {
				return false
			}
			*run = *ev.Run
		}
	case "reset":
		if ev.Run == nil || *ev.Run < *run {
			return false
		}
		*run = *ev.Run
	case "progress":
	default:
		return false
	}
	lw.line([]byte(payload))
	return false
}

// finish ends a done run: a progress line read fresh from the store, then
// done. Workers publish progress after storing a row, so their last
// progress lines can follow the done event; this line replaces them, and
// nothing published later is written.
func (s *server) finish(ctx context.Context, lw *lineWriter, id uuid.UUID, run int) {
	if m, err := s.d.Store.Get(ctx, id); err == nil && m.Run == run {
		lw.progress(m)
	}
	lw.line(doneLine)
	lw.flush()
}
