package blacklist

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

const fetchTimeout = 60 * time.Second

// maxBody caps a downloaded or decompressed list (64 MiB). A var for tests.
var maxBody int64 = 64 << 20

var (
	errTooLarge  = errors.New("blacklist: body over size cap")
	errNoEntries = errors.New("blacklist: no entries parsed")
)

// SourceStatus feeds the blacklist_source table in P1.
type SourceStatus struct {
	Name         string
	LastSyncedAt time.Time
	EntryCount   int
	LastError    string
}

// Refresher downloads every source and swaps in a new Set atomically
// (§4.7, T2.10). A source that fails keeps its previous table.
type Refresher struct {
	srcs   []Source
	client *http.Client
	cur    atomic.Pointer[Set]

	refreshMu sync.Mutex // serialises Refresh
	mu        sync.Mutex // guards lists and status; never held across a fetch
	lists     map[string]list
	status    map[string]SourceStatus
}

// NewRefresher returns a Refresher whose Current() is an empty Set until the
// first Refresh.
func NewRefresher(srcs []Source, client *http.Client) *Refresher {
	if client == nil {
		client = &http.Client{}
	}
	r := &Refresher{srcs: srcs, client: client, lists: map[string]list{}, status: map[string]SourceStatus{}}
	r.cur.Store(&Set{})
	return r
}

// Current returns the live Set; never nil.
func (r *Refresher) Current() *Set { return r.cur.Load() }

// Status returns one entry per source, in source order.
func (r *Refresher) Status() []SourceStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]SourceStatus, len(r.srcs))
	for i, s := range r.srcs {
		st := r.status[s.Name]
		st.Name = s.Name
		out[i] = st
	}
	return out
}

// Refresh fetches every source concurrently, then swaps in a Set built from
// the new tables plus the previous table of each source that failed. It
// returns the failures joined.
func (r *Refresher) Refresh(ctx context.Context) error {
	r.refreshMu.Lock()
	defer r.refreshMu.Unlock()

	type outcome struct {
		l   list
		err error
	}
	outs := make([]outcome, len(r.srcs))
	var wg sync.WaitGroup
	for i, s := range r.srcs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ps, err := r.fetch(ctx, s)
			if err == nil {
				outs[i].l = newList(s, ps)
			}
			outs[i].err = err
		}()
	}
	wg.Wait()

	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	var errs []error
	set := &Set{}
	for i, s := range r.srcs {
		st := r.status[s.Name]
		if err := outs[i].err; err != nil {
			st.LastError = err.Error()
			errs = append(errs, fmt.Errorf("%s: %w", s.Name, err))
		} else {
			r.lists[s.Name] = outs[i].l
			st.LastError = ""
			st.LastSyncedAt = now
			st.EntryCount = outs[i].l.entries
		}
		r.status[s.Name] = st
		if l, ok := r.lists[s.Name]; ok {
			set.lists = append(set.lists, l)
		}
	}
	r.cur.Store(set)
	return errors.Join(errs...)
}

func (r *Refresher) fetch(ctx context.Context, s Source) ([]netip.Prefix, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "proxyprobe-blacklist-sync")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("blacklist: HTTP %d", resp.StatusCode)
	}
	b, err := readCapped(resp.Body)
	if err != nil {
		return nil, err
	}
	var ps []netip.Prefix
	switch s.Format {
	case "netset":
		ps, err = parseNetset(bytes.NewReader(b))
	case "spamhaus_json":
		ps, err = parseSpamhausJSON(bytes.NewReader(b))
	case "sfs_zip":
		ps, err = parseSFSZip(b)
	default:
		err = fmt.Errorf("blacklist: unknown format %q", s.Format)
	}
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, errNoEntries
	}
	return ps, nil
}

// readCapped reads r fully, failing past maxBody.
func readCapped(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxBody+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBody {
		return nil, errTooLarge
	}
	return b, nil
}

// Run refreshes now and then every `every` until ctx ends, logging failures.
func (r *Refresher) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := r.Refresh(ctx); err != nil {
			slog.Warn("blacklist: refresh", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
