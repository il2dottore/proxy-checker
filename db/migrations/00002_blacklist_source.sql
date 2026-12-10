-- +goose Up
-- Sync status of each blacklist source, shown next to its licence.
CREATE TABLE blacklist_source (
    name           text PRIMARY KEY,
    url            text    NOT NULL,
    category       text    NOT NULL,
    licence        text    NOT NULL,
    last_synced_at timestamptz,
    entry_count    integer NOT NULL DEFAULT 0,
    last_error     text    NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE blacklist_source;
