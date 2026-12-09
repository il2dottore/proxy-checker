// Package db embeds the SQL migrations so the binary can apply them itself.
package db

import "embed"

// Migrations holds the goose migration files under migrations/.
//
//go:embed migrations/*.sql
var Migrations embed.FS
