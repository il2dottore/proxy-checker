package blacklist

import (
	"net/netip"

	"github.com/gaissmai/bart"
)

// Hit is one list that contains the looked-up IP.
type Hit struct {
	Name     string
	Category string
}

// Result is a blacklist lookup (§4.7). LimitedData is always true for IPv6:
// few lists cover IPv6, so no hits never means "clean".
type Result struct {
	IP          netip.Addr
	Hits        []Hit
	LimitedData bool
}

type list struct {
	name, category string
	table          *bart.Table[struct{}]
	entries        int
}

// Set is an immutable snapshot of every loaded list. The zero Set is empty.
type Set struct {
	lists []list
}

// newSet builds a Set in srcs order from the prefixes per source name;
// sources with no entry in prefixes are left out.
func newSet(srcs []Source, prefixes map[string][]netip.Prefix) *Set {
	s := &Set{}
	for _, src := range srcs {
		ps, ok := prefixes[src.Name]
		if !ok {
			continue
		}
		s.lists = append(s.lists, newList(src, ps))
	}
	return s
}

func newList(src Source, ps []netip.Prefix) list {
	t := new(bart.Table[struct{}])
	for _, p := range ps {
		t.Insert(p, struct{}{})
	}
	return list{name: src.Name, category: src.Category, table: t, entries: len(ps)}
}

// Lookup checks ip against every list. IPv4-mapped addresses are unmapped
// first. An IPv6 address matches a list when the list holds the address or
// anything inside its /64 (§4.7).
func (s *Set) Lookup(ip netip.Addr) Result {
	ip = ip.Unmap().WithZone("")
	res := Result{IP: ip, Hits: []Hit{}}
	if !ip.IsValid() {
		return res
	}
	var p64 netip.Prefix
	if ip.Is6() {
		res.LimitedData = true
		p64 = netip.PrefixFrom(ip, 64).Masked()
	}
	for _, l := range s.lists {
		if l.table.Contains(ip) || (ip.Is6() && l.table.OverlapsPrefix(p64)) {
			res.Hits = append(res.Hits, Hit{Name: l.name, Category: l.category})
		}
	}
	return res
}
