// Package store keeps live checks in Redis: their metadata and counters, the
// parsed proxies with credentials encrypted, and the result rows. Everything
// about a check expires TTL after it was created.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"proxyprobe/internal/parse"
	"proxyprobe/internal/rating"
	"proxyprobe/internal/secret"
)

// TTL is how long a check lives after it is created. A recheck does not extend it.
const TTL = 30 * time.Minute

// TombstoneTTL keeps 404 vs 410 and "id already used" answerable after the data is gone.
const TombstoneTTL = 7 * 24 * time.Hour

// ActiveKey is the set of check ids that have queued work.
const ActiveKey = "checks:active"

// Check statuses.
const (
	StatusPending = "pending"
	StatusRunning = "running"
	StatusDone    = "done"
	StatusExpired = "expired"
)

// Errors returned for a check in the wrong state.
var (
	ErrExists   = errors.New("store: check id already used")
	ErrNotFound = errors.New("store: check not found")
	ErrExpired  = errors.New("store: check expired")
	ErrStarted  = errors.New("store: check already started")
	ErrNotDone  = errors.New("store: check is not in a state that allows this")
	ErrNoItems  = errors.New("store: check has no proxies")
)

// Settings are the user's choices for a check; they never change afterwards.
type Settings struct {
	Mode         rating.Mode
	Services     []string
	TimeoutSec   int
	UseHTTP2     bool
	Publish      bool
	Source       string
	Locale       string
	ClientIPHash string
}

// Meta is a check's metadata and counters.
type Meta struct {
	ID uuid.UUID
	Settings
	Status                                                         string // pending|running|done|expired
	Run, Total, Skipped, Invalid, Checked, Alive, Rated, Finalized int
	CreatedAt, StartedAt, ExpiresAt                                time.Time
}

// Enqueuer queues a run's items for the workers and marks the check active.
type Enqueuer func(ctx context.Context, id uuid.UUID, run int, itemIDs []string) error

// Store is the Redis repository for live checks.
type Store struct {
	rdb     *redis.Client
	box     *secret.Box
	now     func() time.Time
	enqueue Enqueuer
	ttl     time.Duration
}

// New returns a Store that encrypts credentials with box.
func New(rdb *redis.Client, box *secret.Box) *Store {
	return &Store{rdb: rdb, box: box, now: time.Now, ttl: TTL}
}

// SetNow replaces the clock used for creation times and expiry decisions.
// Redis still expires keys by its own clock, so a replacement clock must stay
// close to real time or the keys vanish early. Call it before using the Store.
func (s *Store) SetNow(now func() time.Time) { s.now = now }

// SetTTL replaces how long a new check lives; end-to-end tests shorten it to
// see an expired check. Non-positive values keep the current TTL. Call it
// before using the Store.
func (s *Store) SetTTL(d time.Duration) {
	if d > 0 {
		s.ttl = d
	}
}

// SetEnqueuer sets the function Start and Recheck use to queue items. Call it
// before using the Store.
func (s *Store) SetEnqueuer(e Enqueuer) { s.enqueue = e }

// EventsChannel is the Pub/Sub channel carrying a check's rows and events.
func EventsChannel(id uuid.UUID) string { return "check:" + id.String() + ":events" }

func metaKey(id uuid.UUID) string   { return "check:" + id.String() }
func itemsKey(id uuid.UUID) string  { return metaKey(id) + ":items" }
func orderKey(id uuid.UUID) string  { return metaKey(id) + ":order" }
func dedupeKey(id uuid.UUID) string { return metaKey(id) + ":keys" }
func rowsKey(id uuid.UUID) string   { return metaKey(id) + ":rows" }
func stagesKey(id uuid.UUID) string { return metaKey(id) + ":stages" }
func seenKey(id uuid.UUID) string   { return "checkseen:" + id.String() }

func (s *Store) nowMS() (time.Time, int64) {
	t := s.now().UTC().Truncate(time.Millisecond)
	return t, t.UnixMilli()
}

// Create stores a new pending check with its first proxies. skipped and
// invalid are the parser's counts for this chunk.
func (s *Store) Create(ctx context.Context, id uuid.UUID, set Settings, proxies []parse.Proxy, skipped, invalid int) (Meta, AddResult, error) {
	now, nowMS := s.nowMS()
	expires := now.Add(s.ttl)
	services, err := json.Marshal(set.Services)
	if err != nil {
		return Meta{}, AddResult{}, err
	}
	if set.Services == nil {
		services = []byte("[]")
	}
	fields := []any{
		"mode", string(set.Mode),
		"services", string(services),
		"timeoutSec", set.TimeoutSec,
		"useHttp2", boolArg(set.UseHTTP2),
		"publish", boolArg(set.Publish),
		"source", set.Source,
		"locale", set.Locale,
		"clientIpHash", set.ClientIPHash,
		"status", StatusPending,
		"run", 1,
		"enqueued", 0,
		"total", 0, "skipped", 0, "invalid", 0,
		"checked", 0, "alive", 0, "rated", 0, "finalized", 0,
		"createdAt", nowMS,
		"startedAt", 0,
		"expiresAt", expires.UnixMilli(),
	}
	res, err := s.add(ctx, id, nowMS, expires.UnixMilli(), fields, proxies, skipped, invalid)
	if err != nil {
		return Meta{}, AddResult{}, err
	}
	m := Meta{
		ID: id, Settings: set, Status: StatusPending, Run: 1,
		Total: res.Accepted, Skipped: res.Skipped, Invalid: invalid,
		CreatedAt: now, ExpiresAt: expires,
	}
	return m, res, nil
}

// Start moves a pending check to running and enqueues its items. Starting a
// running check does nothing; a done check gives ErrNotDone and a check
// without items ErrNoItems.
func (s *Store) Start(ctx context.Context, id uuid.UUID) (Meta, error) {
	if s.enqueue == nil {
		return Meta{}, errors.New("store: no enqueuer set")
	}
	_, nowMS := s.nowMS()
	v, err := startScript.Run(ctx, s.rdb, []string{metaKey(id), orderKey(id)}, nowMS).Slice()
	if err != nil {
		return Meta{}, fmt.Errorf("store: start: %w", err)
	}
	return s.afterRun(ctx, id, v)
}

// Recheck re-runs a done check in place: the run number goes up, stored rows
// and counters are cleared, a reset event is published and every item is
// enqueued again. Any other status gives ErrNotDone.
func (s *Store) Recheck(ctx context.Context, id uuid.UUID) (Meta, error) {
	if s.enqueue == nil {
		return Meta{}, errors.New("store: no enqueuer set")
	}
	_, nowMS := s.nowMS()
	keys := []string{metaKey(id), rowsKey(id), stagesKey(id), orderKey(id)}
	v, err := recheckScript.Run(ctx, s.rdb, keys, nowMS, EventsChannel(id)).Slice()
	if err != nil {
		return Meta{}, fmt.Errorf("store: recheck: %w", err)
	}
	return s.afterRun(ctx, id, v)
}

// afterRun decodes a start or recheck reply, enqueues the run's items and
// records that the run was enqueued. Until that record exists, Start and
// Recheck hand the same run's items out again, so a failed enqueue can be
// retried instead of leaving a running check with nothing queued.
func (s *Store) afterRun(ctx context.Context, id uuid.UUID, v []any) (Meta, error) {
	if len(v) == 0 {
		return Meta{}, errors.New("store: empty script reply")
	}
	code, ok := v[0].(string)
	if !ok {
		return Meta{}, fmt.Errorf("store: unexpected script reply %T", v[0])
	}
	switch code {
	case "ok":
	case "noop":
		if len(v) != 2 {
			return Meta{}, errors.New("store: malformed noop reply")
		}
		return parseMeta(id, v[1])
	default:
		return Meta{}, s.codeErr(ctx, id, code)
	}
	if len(v) != 4 {
		return Meta{}, errors.New("store: malformed run reply")
	}
	run, ok := v[1].(int64)
	if !ok {
		return Meta{}, fmt.Errorf("store: unexpected run type %T", v[1])
	}
	raw, ok := v[2].([]any)
	if !ok {
		return Meta{}, fmt.Errorf("store: unexpected item list type %T", v[2])
	}
	itemIDs := make([]string, len(raw))
	for i, x := range raw {
		if itemIDs[i], ok = x.(string); !ok {
			return Meta{}, fmt.Errorf("store: unexpected item id type %T", x)
		}
	}
	m, err := parseMeta(id, v[3])
	if err != nil {
		return Meta{}, err
	}
	if err := s.enqueue(ctx, id, int(run), itemIDs); err != nil {
		return Meta{}, fmt.Errorf("store: enqueue: %w", err)
	}
	if err := markEnqueued.Run(ctx, s.rdb, []string{metaKey(id)}, run).Err(); err != nil {
		return Meta{}, fmt.Errorf("store: mark enqueued: %w", err)
	}
	return m, nil
}

// Get returns a check's metadata. It gives ErrExpired once the check's expiry
// has passed, even when the keys still exist.
func (s *Store) Get(ctx context.Context, id uuid.UUID) (Meta, error) {
	h, err := s.rdb.HGetAll(ctx, metaKey(id)).Result()
	if err != nil {
		return Meta{}, fmt.Errorf("store: get: %w", err)
	}
	if len(h) == 0 {
		return Meta{}, s.missing(ctx, id)
	}
	m, err := metaFromMap(id, h)
	if err != nil {
		return Meta{}, err
	}
	if !s.now().Before(m.ExpiresAt) {
		return Meta{}, ErrExpired
	}
	return m, nil
}

// Rows returns the current run and the rows stored for it, read atomically.
func (s *Store) Rows(ctx context.Context, id uuid.UUID) (int, [][]byte, error) {
	var meta *redis.SliceCmd
	var vals *redis.StringSliceCmd
	_, err := s.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		meta = p.HMGet(ctx, metaKey(id), "expiresAt", "run")
		vals = p.HVals(ctx, rowsKey(id))
		return nil
	})
	if err != nil {
		return 0, nil, fmt.Errorf("store: rows: %w", err)
	}
	mv := meta.Val()
	if err := s.live(ctx, id, mv[0]); err != nil {
		return 0, nil, err
	}
	run, err := intField(mv[1])
	if err != nil {
		return 0, nil, err
	}
	rows := make([][]byte, len(vals.Val()))
	for i, r := range vals.Val() {
		rows[i] = []byte(r)
	}
	return run, rows, nil
}

// ApplyRow stores a row and updates counters atomically. It drops the row
// (ok=false) when the run differs, the item already has a final row, or the
// check is not running, expired or gone. A stored row is published on
// EventsChannel, so callers must not publish it again. When Finalized reaches
// Total it sets status done, removes the check from the active set and
// publishes {"type":"done"} after the row.
func (s *Store) ApplyRow(ctx context.Context, id uuid.UUID, run int, itemID string, stage string, alive bool, scored bool, row []byte) (bool, Meta, error) {
	_, nowMS := s.nowMS()
	keys := []string{metaKey(id), rowsKey(id), stagesKey(id), itemsKey(id), ActiveKey}
	v, err := applyRowScript.Run(ctx, s.rdb, keys,
		nowMS, run, itemID, stage, boolArg(alive), boolArg(scored), row, EventsChannel(id), id.String(),
	).Slice()
	if err != nil {
		return false, Meta{}, fmt.Errorf("store: apply row: %w", err)
	}
	ok, _ := v[0].(int64)
	if len(v) < 2 {
		return false, Meta{}, nil
	}
	m, err := parseMeta(id, v[1])
	if err != nil {
		return false, Meta{}, err
	}
	return ok == 1, m, nil
}

// live checks an expiresAt value read from a check's metadata: nil means the
// metadata is gone, and a time not after now means the check has expired.
func (s *Store) live(ctx context.Context, id uuid.UUID, expiresAt any) error {
	if expiresAt == nil {
		return s.missing(ctx, id)
	}
	expires, err := msField(expiresAt)
	if err != nil {
		return err
	}
	if !s.now().Before(expires) {
		return ErrExpired
	}
	return nil
}

// missing tells a check that never existed from one whose data is gone.
func (s *Store) missing(ctx context.Context, id uuid.UUID) error {
	n, err := s.rdb.Exists(ctx, seenKey(id)).Result()
	if err != nil {
		return fmt.Errorf("store: tombstone: %w", err)
	}
	if n == 1 {
		return ErrExpired
	}
	return ErrNotFound
}

// codeErr maps a script's status code to an error.
func (s *Store) codeErr(ctx context.Context, id uuid.UUID, code string) error {
	switch code {
	case "exists":
		return ErrExists
	case "notfound":
		return s.missing(ctx, id)
	case "expired":
		return ErrExpired
	case "started":
		return ErrStarted
	case "notdone":
		return ErrNotDone
	case "noitems":
		return ErrNoItems
	}
	return fmt.Errorf("store: unexpected script reply %q", code)
}

func boolArg(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// parseMeta decodes a flat HGETALL reply returned by a script.
func parseMeta(id uuid.UUID, v any) (Meta, error) {
	flat, ok := v.([]any)
	if !ok || len(flat)%2 != 0 {
		return Meta{}, errors.New("store: malformed metadata reply")
	}
	h := make(map[string]string, len(flat)/2)
	for i := 0; i < len(flat); i += 2 {
		k, _ := flat[i].(string)
		val, _ := flat[i+1].(string)
		h[k] = val
	}
	return metaFromMap(id, h)
}

func metaFromMap(id uuid.UUID, h map[string]string) (Meta, error) {
	m := Meta{ID: id, Status: h["status"]}
	m.Mode = rating.Mode(h["mode"])
	m.Source = h["source"]
	m.Locale = h["locale"]
	m.ClientIPHash = h["clientIpHash"]
	m.UseHTTP2 = h["useHttp2"] == "1"
	m.Publish = h["publish"] == "1"
	if s := h["services"]; s != "" && s != "[]" {
		if err := json.Unmarshal([]byte(s), &m.Services); err != nil {
			return Meta{}, fmt.Errorf("store: services: %w", err)
		}
	}
	ints := []struct {
		name string
		dst  *int
	}{
		{"timeoutSec", &m.TimeoutSec}, {"run", &m.Run}, {"total", &m.Total},
		{"skipped", &m.Skipped}, {"invalid", &m.Invalid}, {"checked", &m.Checked},
		{"alive", &m.Alive}, {"rated", &m.Rated}, {"finalized", &m.Finalized},
	}
	for _, f := range ints {
		n, err := strconv.Atoi(h[f.name])
		if err != nil {
			return Meta{}, fmt.Errorf("store: field %s: %w", f.name, err)
		}
		*f.dst = n
	}
	times := []struct {
		name string
		dst  *time.Time
	}{{"createdAt", &m.CreatedAt}, {"startedAt", &m.StartedAt}, {"expiresAt", &m.ExpiresAt}}
	for _, f := range times {
		ms, err := strconv.ParseInt(h[f.name], 10, 64)
		if err != nil {
			return Meta{}, fmt.Errorf("store: field %s: %w", f.name, err)
		}
		if ms != 0 {
			*f.dst = time.UnixMilli(ms).UTC()
		}
	}
	return m, nil
}

func intField(v any) (int, error) {
	s, _ := v.(string)
	return strconv.Atoi(s)
}

func msField(v any) (time.Time, error) {
	s, _ := v.(string)
	ms, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: expiresAt: %w", err)
	}
	return time.UnixMilli(ms).UTC(), nil
}
