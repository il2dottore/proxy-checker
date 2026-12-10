// Package pgtest starts a throwaway migrated Postgres for tests.
package pgtest

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"proxyprobe/internal/store/pg"
)

// Start runs a postgres:17 container, applies the migrations and returns a
// pool. The test is skipped only when Docker is unavailable; a container that
// fails to start fails the test.
func Start(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := StartUnmigrated(t)
	if err := pg.Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

// StartUnmigrated is Start without applying the migrations.
func StartUnmigrated(t *testing.T) *pgxpool.Pool {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	ctr, err := tcpostgres.Run(ctx, "postgres:17",
		tcpostgres.WithDatabase("proxyprobe"),
		tcpostgres.WithUsername("proxyprobe"),
		tcpostgres.WithPassword("proxyprobe"),
		tcpostgres.BasicWaitStrategies(),
		testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").
			WithOccurrence(2).WithStartupTimeout(90*time.Second)),
	)
	// Docker answered above, so a container that fails to start is a real
	// failure; skipping here would hide it in CI.
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(ctr) })
	if err != nil {
		t.Fatalf("postgres container failed to start: %v", err)
	}

	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
