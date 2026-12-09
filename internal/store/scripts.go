package store

import (
	_ "embed"

	"github.com/redis/go-redis/v9"
)

// Every multi-key mutation of a check runs as one of these scripts, so that
// concurrent API and worker calls never observe or produce a half-applied
// change.
var (
	//go:embed lua/add.lua
	addSrc string
	//go:embed lua/start.lua
	startSrc string
	//go:embed lua/recheck.lua
	recheckSrc string
	//go:embed lua/apply_row.lua
	applyRowSrc string
	//go:embed lua/mark_enqueued.lua
	markEnqueuedSrc string

	addScript      = redis.NewScript(addSrc)
	startScript    = redis.NewScript(startSrc)
	recheckScript  = redis.NewScript(recheckSrc)
	applyRowScript = redis.NewScript(applyRowSrc)
	markEnqueued   = redis.NewScript(markEnqueuedSrc)
)
