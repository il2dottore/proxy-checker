package pg

import "time"

// SetClock replaces the cache clock; it exists only for tests.
func SetClock(s *Services, now func() time.Time) { s.now = now }
