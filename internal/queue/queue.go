// Package queue moves a check's items from Redis Streams to the probe
// pipeline: one stream per check, a worker that serves the active checks in
// turn, bounded probe concurrency and reclaim of entries a dead worker left.
package queue

import (
	"context"
	_ "embed"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"proxyprobe/internal/store"
)

// Group is the consumer group every worker reads a check's stream with.
const Group = "workers"

// enqueueChunk bounds the XADDs sent in one pipeline.
const enqueueChunk = 1000

//go:embed lua/activate.lua
var activateSrc string

var activateScript = redis.NewScript(activateSrc)

// StreamKey is the stream holding a check's queued items.
func StreamKey(id uuid.UUID) string { return "check:" + id.String() + ":queue" }

// metaKey is the store's metadata hash of a check.
func metaKey(id uuid.UUID) string { return "check:" + id.String() }

// Enqueue returns the store.Enqueuer that adds one {item, run} entry per item
// to the check's stream, then marks the check active and expires the stream
// with the check. The entries are written before the check becomes active,
// so a worker never sees an active check with a half-written queue.
func Enqueue(rdb *redis.Client) store.Enqueuer {
	return func(ctx context.Context, id uuid.UUID, run int, itemIDs []string) error {
		key := StreamKey(id)
		err := rdb.XGroupCreateMkStream(ctx, key, Group, "0").Err()
		if err != nil && !strings.HasPrefix(err.Error(), "BUSYGROUP") {
			return fmt.Errorf("queue: create group: %w", err)
		}
		for start := 0; start < len(itemIDs); start += enqueueChunk {
			chunk := itemIDs[start:min(start+enqueueChunk, len(itemIDs))]
			_, err := rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
				for _, item := range chunk {
					p.XAdd(ctx, &redis.XAddArgs{Stream: key, Values: []any{"item", item, "run", run}})
				}
				return nil
			})
			if err != nil {
				return fmt.Errorf("queue: add items: %w", err)
			}
		}
		keys := []string{metaKey(id), key, store.ActiveKey}
		if err := activateScript.Run(ctx, rdb, keys, id.String(), run).Err(); err != nil {
			return fmt.Errorf("queue: activate: %w", err)
		}
		return nil
	}
}
