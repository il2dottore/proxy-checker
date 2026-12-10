// Package httpapi serves the public REST API under /api/v1: creating,
// filling, starting and rechecking checks, reading them and following their
// results as an NDJSON stream. The routes and models are generated from
// api/openapi.yaml.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-redis/redis_rate/v10"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"proxyprobe/internal/httpapi/gen"
	"proxyprobe/internal/parse"
	"proxyprobe/internal/secret"
	"proxyprobe/internal/store"
	"proxyprobe/internal/store/pg"
)

// BaseURL is the path prefix of every endpoint.
const BaseURL = "/api/v1"

// DefaultHeartbeat is how often an idle stream sends a heartbeat line.
const DefaultHeartbeat = 15 * time.Second

// DefaultStreamWriteTimeout is how long one batch of stream writes may take.
// The server has no write timeout, so without it a client that stops
// reading would hold its stream until the check expires.
const DefaultStreamWriteTimeout = 30 * time.Second

// Catalog lists the enabled services in display order.
type Catalog interface {
	Enabled(ctx context.Context) ([]pg.ServiceTarget, error)
}

// SourceFetcher downloads a proxy list from a URL and parses it.
type SourceFetcher interface {
	Fetch(ctx context.Context, url string, limit int) (parse.Result, error)
}

// Limits are per-client rate limits; 0 means unlimited.
type Limits struct {
	ChecksPerHour     int
	ProxiesPerDay     int
	URLFetchesPerHour int
}

// Deps are the API's collaborators.
type Deps struct {
	Store *store.Store
	// RDB backs the rate limits and the streams' subscriptions.
	RDB      *redis.Client
	Services Catalog
	Fetcher  SourceFetcher
	Limits   Limits
	// Trusted lists the reverse proxies whose X-Forwarded-For is believed.
	Trusted []netip.Prefix
	// Box keys the client-address hash used for rate limits.
	Box *secret.Box
	Log *slog.Logger
	// Heartbeat overrides DefaultHeartbeat.
	Heartbeat time.Duration
	// StreamWriteTimeout overrides DefaultStreamWriteTimeout.
	StreamWriteTimeout time.Duration
	// Stop, when closed, ends every open stream so a graceful shutdown does
	// not wait for them.
	Stop <-chan struct{}
}

type server struct {
	d       Deps
	limiter *redis_rate.Limiter
}

var _ gen.ServerInterface = (*server)(nil)

// NewServer returns the API handler.
func NewServer(d Deps) http.Handler {
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.Heartbeat <= 0 {
		d.Heartbeat = DefaultHeartbeat
	}
	if d.StreamWriteTimeout <= 0 {
		d.StreamWriteTimeout = DefaultStreamWriteTimeout
	}
	s := &server{d: d, limiter: redis_rate.NewLimiter(d.RDB)}

	r := chi.NewRouter()
	r.Use(s.recoverer)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) { writeProblem(w, errRouteNotFound) })
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) { writeProblem(w, errMethod) })
	return gen.HandlerWithOptions(s, gen.ChiServerOptions{
		BaseURL:          BaseURL,
		BaseRouter:       r,
		ErrorHandlerFunc: s.paramError,
	})
}

// recoverer turns a panic into a 500 problem instead of a dropped connection.
func (s *server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(v)
				}
				s.d.Log.Error("panic", "path", r.URL.Path, "panic", v)
				writeProblem(w, errInternal)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// paramError answers a path parameter the generated router could not bind.
func (s *server) paramError(w http.ResponseWriter, _ *http.Request, err error) {
	var pe *gen.InvalidParamFormatError
	if errors.As(err, &pe) && pe.ParamName == "checkId" {
		writeProblem(w, validation("checkId", "must be a UUID version 7"))
		return
	}
	writeProblem(w, errMalformed)
}

// checkID rejects ids that are not UUID version 7.
func checkID(id uuid.UUID) error {
	if id.Version() != 7 || id.Variant() != uuid.RFC4122 {
		return validation("checkId", "must be a UUID version 7")
	}
	return nil
}

// writeJSON writes v with the given status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
