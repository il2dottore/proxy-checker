//go:build live

package blacklist

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLiveSources fetches every real source (network needed; not in CI).
func TestLiveSources(t *testing.T) {
	srcs, err := LoadSources("../../../data/blacklists.yaml")
	require.NoError(t, err)
	r := NewRefresher(srcs, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	assert.NoError(t, r.Refresh(ctx))
	for _, st := range r.Status() {
		t.Logf("%-20s entries=%d err=%q", st.Name, st.EntryCount, st.LastError)
		assert.Positive(t, st.EntryCount, st.Name)
	}
}
