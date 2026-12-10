package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/intel/blacklist"
	"proxyprobe/internal/store/pg"
	"proxyprobe/internal/testutil/pgtest"
)

func TestMigrateSeedsServices(t *testing.T) {
	pool := pgtest.Start(t)
	got, err := pg.NewServices(pool).Enabled(context.Background())
	require.NoError(t, err)
	require.Len(t, got, 11)

	by := map[string]pg.ServiceTarget{}
	for _, s := range got {
		by[s.Code] = s
	}
	assert.Equal(t, "facebook", got[0].Code)
	assert.Equal(t, "youtube", got[10].Code)
	assert.Equal(t, "https://www.google.com/", by["google"].ProbeURL)
	assert.Equal(t, "<title>Google</title>", by["google"].Marker)
	assert.Equal(t, "Google", by["google"].DisplayName)
	assert.Equal(t, "<title>Яндекс", by["yandex"].Marker)

	// Migrating again is a no-op.
	require.NoError(t, pg.Migrate(context.Background(), pool))
}

func TestServicesDisabledHidden(t *testing.T) {
	pool := pgtest.Start(t)
	ctx := context.Background()
	_, err := pool.Exec(ctx, `UPDATE service_target SET enabled=false WHERE code='tiktok'`)
	require.NoError(t, err)
	got, err := pg.NewServices(pool).Enabled(ctx)
	require.NoError(t, err)
	assert.Len(t, got, 10)
	for _, s := range got {
		assert.NotEqual(t, "tiktok", s.Code)
	}
}

func TestWriteBlacklistStatusUpsert(t *testing.T) {
	pool := pgtest.Start(t)
	ctx := context.Background()
	srcs := []blacklist.Source{
		{Name: "a", URL: "https://a.example/list", Category: "spam", Licence: "CC0"},
		{Name: "b", URL: "https://b.example/list", Category: "attacks", Licence: "MIT"},
	}
	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := t1.Add(12 * time.Hour)
	require.NoError(t, pg.WriteBlacklistStatus(ctx, pool, srcs, []blacklist.SourceStatus{
		{Name: "a", LastSyncedAt: t1, EntryCount: 5},
		{Name: "b", LastError: "boom"},
	}))
	require.NoError(t, pg.WriteBlacklistStatus(ctx, pool, srcs, []blacklist.SourceStatus{
		{Name: "a", LastSyncedAt: t2, EntryCount: 9},
		{Name: "b", LastSyncedAt: t2, EntryCount: 3},
	}))

	var n int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM blacklist_source`).Scan(&n))
	assert.Equal(t, 2, n)

	var url string
	var synced *time.Time
	var count int
	var lastErr string
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT url, last_synced_at, entry_count, last_error FROM blacklist_source WHERE name='a'`).
		Scan(&url, &synced, &count, &lastErr))
	assert.Equal(t, "https://a.example/list", url)
	require.NotNil(t, synced)
	assert.True(t, synced.Equal(t2))
	assert.Equal(t, 9, count)
	assert.Empty(t, lastErr)

	require.NoError(t, pool.QueryRow(ctx,
		`SELECT last_error FROM blacklist_source WHERE name='b'`).Scan(&lastErr))
	assert.Empty(t, lastErr, "latest values replace the earlier error")
}

func TestWriteBlacklistStatusNeverSynced(t *testing.T) {
	pool := pgtest.Start(t)
	ctx := context.Background()
	srcs := []blacklist.Source{{Name: "a", URL: "u", Category: "spam", Licence: "l"}}
	require.NoError(t, pg.WriteBlacklistStatus(ctx, pool, srcs, []blacklist.SourceStatus{{Name: "a", LastError: "x"}}))
	var synced *time.Time
	require.NoError(t, pool.QueryRow(ctx, `SELECT last_synced_at FROM blacklist_source WHERE name='a'`).Scan(&synced))
	assert.Nil(t, synced)
}

func TestMigrateConcurrent(t *testing.T) {
	pool := pgtest.StartUnmigrated(t)
	ctx := context.Background()
	const n = 12
	errs := make(chan error, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		// Each caller gets its own pool, like separate processes would.
		p, err := pgxpool.New(ctx, pool.Config().ConnString())
		require.NoError(t, err)
		t.Cleanup(p.Close)
		go func() { <-start; errs <- pg.Migrate(ctx, p) }()
	}
	close(start)
	for i := 0; i < n; i++ {
		require.NoError(t, <-errs)
	}
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM service_target`).Scan(&count))
	assert.Equal(t, 11, count)
}

func TestServicesCacheTTL(t *testing.T) {
	pool := pgtest.Start(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	a := pg.NewServices(pool)
	pg.SetClock(a, clock)
	got, err := a.Enabled(ctx)
	require.NoError(t, err)
	require.Len(t, got, 11)

	_, err = pool.Exec(ctx, `UPDATE service_target SET enabled=false WHERE code='tiktok'`)
	require.NoError(t, err)

	// Hit: the change stays hidden inside the TTL.
	now = now.Add(4*time.Minute + 59*time.Second)
	got, err = a.Enabled(ctx)
	require.NoError(t, err)
	assert.Len(t, got, 11)

	// Mutating a returned slice does not corrupt the cache.
	got[0].Code = "changed"
	got, err = a.Enabled(ctx)
	require.NoError(t, err)
	assert.Equal(t, "facebook", got[0].Code)

	// A second caller has its own cache and sees the change at once.
	b := pg.NewServices(pool)
	pg.SetClock(b, clock)
	got, err = b.Enabled(ctx)
	require.NoError(t, err)
	assert.Len(t, got, 10)

	// Expiry: after 5 minutes the first caller reloads.
	now = now.Add(time.Second)
	got, err = a.Enabled(ctx)
	require.NoError(t, err)
	assert.Len(t, got, 10)
}
