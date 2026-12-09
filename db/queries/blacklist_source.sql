-- name: UpsertBlacklistSource :exec
INSERT INTO blacklist_source (name, url, category, licence, last_synced_at, entry_count, last_error)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (name) DO UPDATE SET
    url            = EXCLUDED.url,
    category       = EXCLUDED.category,
    licence        = EXCLUDED.licence,
    last_synced_at = EXCLUDED.last_synced_at,
    entry_count    = EXCLUDED.entry_count,
    last_error     = EXCLUDED.last_error;
