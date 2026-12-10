// Package netguard filters outbound destinations after DNS resolution so
// probes and fetches cannot be aimed at private, reserved or own addresses.
package netguard

import (
	"errors"
	"net"
	"net/netip"
	"syscall"

	"github.com/gaissmai/bart"
)

// ErrBlocked is returned when a destination is refused.
var ErrBlocked = errors.New("netguard: destination not allowed")

// reserved lists the IPv4 and IPv6 ranges that are never valid destinations.
// IPv4-mapped IPv6 addresses are unmapped before lookup, so ::ffff:0:0/96 is
// covered by the IPv4 entries.
var reserved = []string{
	// IPv4
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8",
	"169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24",
	"192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24",
	"224.0.0.0/4", "240.0.0.0/4",
	// IPv6
	"::/128", "::1/128", "64:ff9b::/96", "100::/64", "2001:db8::/32",
	"fc00::/7", "fe80::/10", "ff00::/8",
}

// Guard decides whether a resolved destination may be dialled.
type Guard struct {
	deny  bart.Table[struct{}]
	allow bart.Table[struct{}]
	ports map[uint16]struct{}
}

// New builds a Guard. own are the service's own prefixes (denied on top of the
// reserved ranges); allow overrides the deny table and is meant for test
// environments; deniedPorts are refused for every address.
func New(own, allow []netip.Prefix, deniedPorts []uint16) *Guard {
	g := &Guard{ports: make(map[uint16]struct{}, len(deniedPorts))}
	for _, s := range reserved {
		g.deny.Insert(netip.MustParsePrefix(s), struct{}{})
	}
	for _, p := range own {
		g.deny.Insert(p.Masked(), struct{}{})
	}
	for _, p := range allow {
		g.allow.Insert(p.Masked(), struct{}{})
	}
	for _, p := range deniedPorts {
		g.ports[p] = struct{}{}
	}
	return g
}

// Allowed reports whether ap may be dialled.
func (g *Guard) Allowed(ap netip.AddrPort) bool {
	if _, bad := g.ports[ap.Port()]; bad {
		return false
	}
	ip := ap.Addr().Unmap()
	if !ip.IsValid() {
		return false
	}
	if _, ok := g.allow.Lookup(ip); ok {
		return true
	}
	_, denied := g.deny.Lookup(ip)
	return !denied
}

// Control is a net.Dialer.Control hook. The address is already resolved, so
// a hostname cannot slip a private IP past the check.
func (g *Guard) Control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !g.Allowed(ap) {
		return ErrBlocked
	}
	return nil
}

// Dialer returns a net.Dialer that refuses disallowed destinations.
func (g *Guard) Dialer() *net.Dialer {
	return &net.Dialer{Control: g.Control}
}
