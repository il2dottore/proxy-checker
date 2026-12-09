// Package echo serves the exit-IP echo endpoint: {"ip":"<client ip>"}.
package echo

import (
	"encoding/json"
	"net/http"
	"net/netip"

	"proxyprobe/internal/clientip"
)

// Handler answers GET / and HEAD / with the client IP as JSON. The IP is the
// connection's peer address, unmapped; only when that peer is in
// trusted (Caddy) is the rightmost X-Forwarded-For entry used instead,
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
		ip, ok := clientip.From(r, trusted)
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
