package pg

import (
	"context"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"proxyprobe/internal/intel/blacklist"
	"proxyprobe/internal/store/pg/db"
)

// WriteBlacklistStatus upserts one row per source, keyed by name, with the
// source metadata and its latest sync status. A source without a status, or
// with a zero LastSyncedAt, is stored as never synced.
func WriteBlacklistStatus(ctx context.Context, pool *pgxpool.Pool, srcs []blacklist.Source, st []blacklist.SourceStatus) error {
	byName := make(map[string]blacklist.SourceStatus, len(st))
	for _, s := range st {
		byName[s.Name] = s
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("write blacklist status: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	for _, src := range srcs {
		s := byName[src.Name]
		synced := pgtype.Timestamptz{}
		if !s.LastSyncedAt.IsZero() {
			synced = pgtype.Timestamptz{Time: s.LastSyncedAt, Valid: true}
		}
		entries := min(s.EntryCount, math.MaxInt32)
		if err := q.UpsertBlacklistSource(ctx, db.UpsertBlacklistSourceParams{
			Name: src.Name, Url: src.URL, Category: src.Category, Licence: src.Licence,
			LastSyncedAt: synced, EntryCount: int32(entries), LastError: s.LastError, //nolint:gosec // clamped to MaxInt32 above
		}); err != nil {
			return fmt.Errorf("write blacklist status %q: %w", src.Name, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("write blacklist status: %w", err)
	}
	return nil
}
