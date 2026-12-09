package pg

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"proxyprobe/internal/store/pg/db"
)

// servicesTTL is how long the enabled-service list is served from memory.
const servicesTTL = 5 * time.Minute

// ServiceTarget is one site a proxy is probed against.
type ServiceTarget struct {
	Code, DisplayName, ProbeURL, Marker string
	Sort                                int
}

// Services serves the enabled service catalogue, cached for a few minutes.
type Services struct {
	q   *db.Queries
	now func() time.Time

	mu        sync.Mutex
	cached    []ServiceTarget
	expiresAt time.Time
}

// NewServices returns a catalogue reader backed by pool.
func NewServices(pool *pgxpool.Pool) *Services {
	return &Services{q: db.New(pool), now: time.Now}
}

// Enabled returns the enabled targets ordered by sort then code. The result
// is a copy the caller may modify.
func (s *Services) Enabled(ctx context.Context) ([]ServiceTarget, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cached == nil || !s.now().Before(s.expiresAt) {
		rows, err := s.q.ListEnabledServiceTargets(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]ServiceTarget, len(rows))
		for i, r := range rows {
			out[i] = ServiceTarget{Code: r.Code, DisplayName: r.DisplayName, ProbeURL: r.ProbeUrl, Marker: r.Marker, Sort: int(r.Sort)}
		}
		s.cached, s.expiresAt = out, s.now().Add(servicesTTL)
	}
	return append([]ServiceTarget(nil), s.cached...), nil
}
