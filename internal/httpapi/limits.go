package httpapi

import (
	"context"
	"math"
	"net/http"
	"net/netip"
	"time"

	"github.com/go-redis/redis_rate/v10"

	"proxyprobe/internal/clientip"
)

// Rate-limit kinds; each has its own budget per client.
const (
	kindChecks  = "checks"
	kindProxies = "proxies"
	kindURLs    = "urls"
)

// clientKey identifies the caller for rate limits: a keyed hash of its
// address, so raw addresses are never stored. An IPv6 client is keyed by its
// /64, since one subscriber usually holds a whole /64 and could otherwise
// rotate addresses for fresh budgets. A request from a trusted proxy without
// a usable X-Forwarded-For shares one budget.
func (s *server) clientKey(r *http.Request) string {
	return s.d.Box.MAC("ip", []byte(limitAddr(r, s.d.Trusted)))
}

// limitAddr is the address string a client's budgets are keyed by.
func limitAddr(r *http.Request, trusted []netip.Prefix) string {
	ip, ok := clientip.From(r, trusted)
	if !ok {
		return "unknown"
	}
	if ip.Is6() && !ip.Is4In6() {
		return netip.PrefixFrom(ip, 64).Masked().String()
	}
	return ip.String()
}

// limitFor returns the configured limit of a kind; a zero rate means
// unlimited.
func (s *server) limitFor(kind string) redis_rate.Limit {
	switch kind {
	case kindChecks:
		return redis_rate.PerHour(s.d.Limits.ChecksPerHour)
	case kindProxies:
		n := s.d.Limits.ProxiesPerDay
		return redis_rate.Limit{Rate: n, Burst: n, Period: 24 * time.Hour}
	case kindURLs:
		return redis_rate.PerHour(s.d.Limits.URLFetchesPerHour)
	}
	return redis_rate.Limit{}
}

// allow spends n units of the client's budget of kind under the key
// rl:{kind}:{clientIPHash}. It returns a rate-limited problem when the budget
// is short, and does nothing when the limit is 0 or n is 0.
func (s *server) allow(ctx context.Context, kind, client string, n int) error {
	lim := s.limitFor(kind)
	if lim.Rate <= 0 || n <= 0 {
		return nil
	}
	res, err := s.limiter.AllowN(ctx, "rl:"+kind+":"+client, lim, n)
	if err != nil {
		return err
	}
	if res.Allowed >= n {
		return nil
	}
	wait := res.RetryAfter
	if wait < 0 {
		// More than a whole period's budget was asked for at once.
		wait = lim.Period
	}
	return rateLimited(max(1, int(math.Ceil(wait.Seconds()))))
}
