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
	// streamWriteTimeout ends a stream whose client stops reading: the
	// server has no write timeout, so without it a stalled client would hold
	// the handler until the check expires.
	streamWriteTimeout = 30 * time.Second
)

var (
	heartbeatLine = []byte(`{"type":"heartbeat"}`)
	doneLine      = []byte(`{"type":"done"}`)
)

// lineWriter writes NDJSON lines and remembers the first write error, after
// which the client is gone and the stream ends.
type lineWriter struct {
	w   io.Writer
	rc  *http.ResponseController
	err error
}

// arm gives the next batch of writes streamWriteTimeout to complete.
func (l *lineWriter) arm() {
	// Not every ResponseWriter supports deadlines; the stream works without.
	_ = l.rc.SetWriteDeadline(time.Now().Add(streamWriteTimeout))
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

	lw := &lineWriter{w: w, rc: http.NewResponseController(w)}
	lw.arm()
	// A pending check has nothing to report until it starts.
	if meta.Status != store.StatusPending {
		lw.progress(meta)
	}
	for _, row := range rows {
		lw.line(row)
	}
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
