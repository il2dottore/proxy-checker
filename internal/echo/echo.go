// Package echo serves the exit-IP echo endpoint (T2.8): {"ip":"<client ip>"}.
package echo

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
)

// ParsePrefixes parses trusted-proxy CIDRs; blank entries are skipped.
func ParsePrefixes(ss []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, s := range ss {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return nil, fmt.Errorf("echo: trusted proxy %q: %w", s, err)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// Handler answers GET / and HEAD / with the client IP as JSON. The IP is the
// connection's peer address, unmapped (T2.6); only when that peer is in
// trusted (Caddy, T2.8) is the rightmost X-Forwarded-For entry used instead,
// so an untrusted client cannot spoof its address.
func Handler(trusted []netip.Prefix) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		ip, ok := clientIP(r, trusted)
		if !ok {
			http.Error(w, "cannot determine client address", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(struct {
			IP string `json:"ip"`
		}{ip.String()})
	})
}

func clientIP(r *http.Request, trusted []netip.Prefix) (netip.Addr, bool) {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	remote := ap.Addr().Unmap().WithZone("")
	if !isTrusted(remote, trusted) {
		return remote, true
	}
	vals := r.Header.Values("X-Forwarded-For")
	if len(vals) == 0 {
		return netip.Addr{}, false
	}
	last := vals[len(vals)-1]
	if i := strings.LastIndexByte(last, ','); i >= 0 {
		last = last[i+1:]
	}
	a, err := netip.ParseAddr(strings.TrimSpace(last))
	if err != nil {
		return netip.Addr{}, false
	}
	return a.Unmap().WithZone(""), true
}

func isTrusted(a netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
