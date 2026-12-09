package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"proxyprobe/internal/clientip"
	"proxyprobe/internal/config"
	"proxyprobe/internal/fetch"
	"proxyprobe/internal/httpapi"
	"proxyprobe/internal/metrics"
	"proxyprobe/internal/netguard"
	"proxyprobe/internal/queue"
	"proxyprobe/internal/secret"
	"proxyprobe/internal/store"
	"proxyprobe/internal/store/pg"
)

// apiLocal is what the api needs from its settings before connecting anywhere.
type apiLocal struct {
	box     *secret.Box
	trusted []netip.Prefix
	guard   *netguard.Guard
}

// loadAPILocal checks the settings that need no network, so a bad key or
// CIDR stops the process before it connects anywhere.
func loadAPILocal(cfg config.API) (*apiLocal, error) {
	box, err := secret.New(cfg.CredentialsKey)
	if err != nil {
		return nil, err // the error never contains the key
	}
	trusted, err := clientip.ParsePrefixes(cfg.TrustedProxies)
	if err != nil {
		return nil, fmt.Errorf("API_TRUSTED_PROXIES: %w", err)
	}
	own, err := clientip.ParsePrefixes(cfg.OwnPrefixes)
	if err != nil {
		return nil, fmt.Errorf("SSRF_OWN_PREFIXES: %w", err)
	}
	allow, err := clientip.ParsePrefixes(cfg.AllowPrefixes)
	if err != nil {
		return nil, fmt.Errorf("SSRF_ALLOW_PREFIXES: %w", err)
	}
	return &apiLocal{box: box, trusted: trusted, guard: netguard.New(own, allow, cfg.DeniedPorts)}, nil
}

// runAPI serves the REST API until SIGINT/SIGTERM, then ends open streams
// and lets in-flight requests finish.
func runAPI(log *slog.Logger) int {
	cfg, err := config.LoadAPI()
	if err != nil {
		log.Error("config", "err", err)
		return 1
	}
	local, err := loadAPILocal(cfg)
	if err != nil {
		log.Error("config", "err", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ropts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		// The URL may hold a password, so neither it nor the parse error is logged.
		log.Error("config", "err", "REDIS_URL is not a valid Redis URL")
		return 1
	}
	rdb := redis.NewClient(ropts)
	defer func() { _ = rdb.Close() }()
	pcfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		log.Error("config", "err", "DATABASE_URL is not a valid Postgres URL")
		return 1
	}
	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		log.Error("postgres", "err", err)
		return 1
	}
	defer pool.Close()
	if err := pg.Migrate(ctx, pool); err != nil {
		log.Error("migrate", "err", err)
		return 1
	}

	st := store.New(rdb, local.box)
	st.SetEnqueuer(queue.Enqueue(rdb))
	stopStreams := make(chan struct{})
	handler := httpapi.NewServer(httpapi.Deps{
		Store:    st,
		RDB:      rdb,
		Services: pg.NewServices(pool),
		Fetcher:  fetch.NewFetcher(local.guard, cfg.UserAgent),
		Limits: httpapi.Limits{
			ChecksPerHour:     cfg.ChecksPerHour,
			ProxiesPerDay:     cfg.ProxiesPerDay,
			URLFetchesPerHour: cfg.URLFetchesPerHour,
		},
		Trusted: local.trusted,
		Box:     local.box,
		Log:     log,
		Stop:    stopStreams,
	})

	// WriteTimeout stays 0: a result stream is open for up to the check's lifetime.
	srv := &http.Server{Addr: cfg.Addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metrics.Handler())
	msrv := &http.Server{Addr: cfg.MetricsAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	errc := make(chan error, 2)
	go func() { errc <- fmt.Errorf("api server: %w", srv.ListenAndServe()) }()
	go func() { errc <- fmt.Errorf("metrics server: %w", msrv.ListenAndServe()) }()
	log.Info("api listening", "addr", cfg.Addr, "metrics", cfg.MetricsAddr)

	code := 0
	select {
	case err := <-errc:
		log.Error("serve", "err", err)
		code = 1
	case <-ctx.Done():
	}
	stop()
	close(stopStreams)
	sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	for _, s := range []*http.Server{srv, msrv} {
		if err := s.Shutdown(sctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("shutdown", "err", err)
			code = 1
		}
	}
	log.Info("api stopped")
	return code
}
