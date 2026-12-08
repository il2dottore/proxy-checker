// Package geo looks up country, region, city and ASN in the GeoLite2 City and
// ASN databases, hot-swapping them when geoipupdate replaces the files
// (T2.10, §6.4 "geo").
package geo

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
)

// Info is the geo/ASN data for one IP (§6.4 "geo"). Zero when unknown.
type Info struct {
	CountryCode string
	Country     string
	Region      string
	City        string
	ASN         uint32
	Org         string
}

var errClosed = errors.New("geo: database closed")

// closeDelay is how long a swapped-out reader stays open, so lookups that
// loaded it just before the swap never touch unmapped memory.
const closeDelay = time.Minute

type readers struct {
	city, asn       *maxminddb.Reader
	cityMod, asnMod time.Time
}

func (r *readers) close() {
	_ = r.city.Close()
	_ = r.asn.Close()
}

// DB is a hot-swappable pair of GeoLite2 readers. Safe for concurrent use.
type DB struct {
	cityPath, asnPath string
	cur               atomic.Pointer[readers]
	mu                sync.Mutex // serialises Reload
}

// Open opens both databases. Replace the files only by rename (as
// geoipupdate does): overwriting one in place under a live mmap crashes the
// process.
func Open(cityPath, asnPath string) (*DB, error) {
	d := &DB{cityPath: cityPath, asnPath: asnPath}
	r, err := d.open()
	if err != nil {
		return nil, err
	}
	d.cur.Store(r)
	return d, nil
}

func (d *DB) open() (*readers, error) {
	cs, err := os.Stat(d.cityPath)
	if err != nil {
		return nil, err
	}
	as, err := os.Stat(d.asnPath)
	if err != nil {
		return nil, err
	}
	city, err := maxminddb.Open(d.cityPath)
	if err != nil {
		return nil, err
	}
	asn, err := maxminddb.Open(d.asnPath)
	if err != nil {
		_ = city.Close()
		return nil, err
	}
	return &readers{city: city, asn: asn, cityMod: cs.ModTime(), asnMod: as.ModTime()}, nil
}

// Reload reopens both files and swaps them in atomically. On error the old
// readers stay in use.
func (d *DB) Reload() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cur.Load() == nil {
		return errClosed
	}
	r, err := d.open()
	if err != nil {
		return err
	}
	old := d.cur.Swap(r)
	if old != nil {
		time.AfterFunc(closeDelay, old.close)
	}
	return nil
}

// Close retires the current readers. Later lookups return zero Info; the
// files are unmapped after closeDelay, so lookups already in flight finish
// safely (an unmapped read would be an unrecoverable SIGSEGV).
func (d *DB) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if r := d.cur.Swap(nil); r != nil {
		time.AfterFunc(closeDelay, r.close)
	}
	return nil
}

type cityRecord struct {
	Country struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
	Subdivisions []struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
}

type asnRecord struct {
	ASN uint32 `maxminddb:"autonomous_system_number"`
	Org string `maxminddb:"autonomous_system_organization"`
}

// Lookup returns the Info for ip; zero Info when not found or on any error.
func (d *DB) Lookup(ip netip.Addr) Info {
	r := d.cur.Load()
	if r == nil || !ip.IsValid() {
		return Info{}
	}
	ip = ip.Unmap().WithZone("")
	var info Info
	var c cityRecord
	if res := r.city.Lookup(ip); res.Found() && res.Decode(&c) == nil {
		info.CountryCode = c.Country.ISOCode
		info.Country = c.Country.Names["en"]
		if len(c.Subdivisions) > 0 {
			info.Region = c.Subdivisions[0].Names["en"]
		}
		info.City = c.City.Names["en"]
	}
	var a asnRecord
	if res := r.asn.Lookup(ip); res.Found() && res.Decode(&a) == nil {
		info.ASN = a.ASN
		info.Org = a.Org
	}
	return info
}

// Watch reloads the databases whenever either file's mtime changes, checking
// every `every`, until ctx ends (T2.10: geoipupdate replaces them weekly).
func (d *DB) Watch(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		r := d.cur.Load()
		if r == nil {
			return
		}
		cs, err1 := os.Stat(d.cityPath)
		as, err2 := os.Stat(d.asnPath)
		if err := errors.Join(err1, err2); err != nil {
			slog.Warn("geo: stat", "err", err)
			continue
		}
		if cs.ModTime().Equal(r.cityMod) && as.ModTime().Equal(r.asnMod) {
			continue
		}
		if err := d.Reload(); err != nil {
			slog.Warn("geo: reload", "err", err)
		}
	}
}
