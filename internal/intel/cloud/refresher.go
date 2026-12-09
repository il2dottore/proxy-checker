package cloud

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

	"github.com/gaissmai/bart"
)

const fetchTimeout = 60 * time.Second

// maxBody caps a downloaded range file (64 MiB). A var for tests.
var maxBody int64 = 64 << 20

var (
	errTooLarge  = errors.New("cloud: body over size cap")
	errNoEntries = errors.New("cloud: no prefixes parsed")
)

// Refresher downloads every source and swaps in one merged prefix table
// atomically. A source that fails keeps its previous prefixes.
type Refresher struct {
	srcs   []Source
	client *http.Client
	cur    atomic.Pointer[bart.Table[struct{}]]

	refreshMu sync.Mutex // serialises Refresh and guards prefixes
	prefixes  map[string][]netip.Prefix
}

// NewRefresher returns a Refresher that contains nothing until the first
// successful Refresh.
func NewRefresher(srcs []Source, client *http.Client) *Refresher {
	if client == nil {
		client = &http.Client{}
	}
	r := &Refresher{srcs: srcs, client: client, prefixes: map[string][]netip.Prefix{}}
	r.cur.Store(new(bart.Table[struct{}]))
	return r
}

// Contains reports whether ip lies in any loaded cloud range.
func (r *Refresher) Contains(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if !ip.IsValid() {
		return false
	}
	return r.cur.Load().Contains(ip)
}

// Refresh fetches every source concurrently, then swaps in a table built
// from the new prefixes plus the previous ones of each failed source. It
// returns the failures joined.
func (r *Refresher) Refresh(ctx context.Context) error {
	r.refreshMu.Lock()
	defer r.refreshMu.Unlock()

	type outcome struct {
		ps  []netip.Prefix
		err error
	}
	outs := make([]outcome, len(r.srcs))
	var wg sync.WaitGroup
	for i, s := range r.srcs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i].ps, outs[i].err = r.fetch(ctx, s)
		}()
	}
	wg.Wait()

	var errs []error
	t := new(bart.Table[struct{}])
	for i, s := range r.srcs {
		if err := outs[i].err; err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.Name, err))
		} else {
			r.prefixes[s.Name] = outs[i].ps
		}
		for _, p := range r.prefixes[s.Name] {
			t.Insert(p, struct{}{})
		}
	}
	r.cur.Store(t)
	return errors.Join(errs...)
}

func (r *Refresher) fetch(ctx context.Context, s Source) ([]netip.Prefix, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "proxyprobe-cloud-sync")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("cloud: HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBody {
		return nil, errTooLarge
	}
	rd := bytes.NewReader(b)
	var ps []netip.Prefix
	switch s.Format {
	case "aws_json":
		ps, err = parseAWS(rd)
	case "gcp_json":
		ps, err = parseGCP(rd)
	case "oracle_json":
		ps, err = parseOracle(rd)
	case "csv_first_col":
		ps, err = parseCSVFirstCol(rd)
	case "netset":
		ps, err = parseNetset(rd)
	default:
		err = fmt.Errorf("cloud: unknown format %q", s.Format)
	}
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, errNoEntries
	}
	return ps, nil
}

// Run refreshes now and then every `every` until ctx ends, logging failures.
func (r *Refresher) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := r.Refresh(ctx); err != nil {
			slog.Warn("cloud: refresh", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
