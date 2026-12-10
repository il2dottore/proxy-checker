package main

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"proxyprobe/internal/clientip"
	"proxyprobe/internal/config"
	"proxyprobe/internal/intel/blacklist"
	"proxyprobe/internal/intel/cloud"
	"proxyprobe/internal/intel/geo"
	"proxyprobe/internal/intel/iptype"
	"proxyprobe/internal/metrics"
	"proxyprobe/internal/netguard"
	"proxyprobe/internal/probe"
	"proxyprobe/internal/queue"
	"proxyprobe/internal/secret"
	"proxyprobe/internal/store"
	"proxyprobe/internal/store/pg"
)

// Refresh cadences and time limits of the worker's reference data.
const (
	geoWatchEvery      = time.Hour
	blacklistEvery     = 12 * time.Hour
	cloudEvery         = 7 * 24 * time.Hour
	initialSyncLimit   = 2 * time.Minute // first blacklist and cloud sync before probing starts
	feedTimeout        = 5 * time.Minute // one download of a blacklist or cloud feed
	statusWriteTimeout = 30 * time.Second
)

// intelData is the worker's reference data, loaded from local files.
type intelData struct {
	geo         *geo.DB
	blSources   []blacklist.Source
	cloudSrcs   []cloud.Source
	mobile      map[uint32]bool
	hosting     map[uint32]bool
	echoRoots   *x509.CertPool
	guard       *netguard.Guard
	credentials *secret.Box
}

// loadLocal checks every setting and local file the worker needs, before
// any network connection is made.
func loadLocal(cfg config.Worker) (*intelData, error) {
	box, err := secret.New(cfg.CredentialsKey)
	if err != nil {
		return nil, err // the error never contains the key
	}
	own, err := clientip.ParsePrefixes(cfg.OwnPrefixes)
	if err != nil {
		return nil, fmt.Errorf("SSRF_OWN_PREFIXES: %w", err)
	}
	allow, err := clientip.ParsePrefixes(cfg.AllowPrefixes)
	if err != nil {
		return nil, fmt.Errorf("SSRF_ALLOW_PREFIXES: %w", err)
	}
	roots, err := echoRoots(cfg.EchoCAFile)
	if err != nil {
		return nil, err
	}
	d := &intelData{echoRoots: roots, guard: netguard.New(own, allow, cfg.DeniedPorts), credentials: box}
	if d.blSources, err = blacklist.LoadSources(cfg.BlacklistSources); err != nil {
		return nil, err
	}
	if d.cloudSrcs, err = cloud.LoadSources(cfg.CloudSources); err != nil {
		return nil, err
	}
	if d.mobile, err = iptype.LoadASNs(cfg.MobileASNs); err != nil {
		return nil, err
	}
	if d.hosting, err = iptype.LoadASNs(cfg.HostingASNs); err != nil {
		return nil, err
	}
	if d.geo, err = geo.Open(cfg.GeoCityPath, cfg.GeoASNPath); err != nil {
		return nil, err
	}
	return d, nil
}

// echoRoots returns the system roots plus the certificates in caFile, if set.
func echoRoots(caFile string) (*x509.CertPool, error) {
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if caFile == "" {
		return pool, nil
	}
	pem, err := os.ReadFile(caFile) //nolint:gosec // operator-supplied config path
	if err != nil {
		return nil, fmt.Errorf("ECHO_CA_FILE: %w", err)
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("ECHO_CA_FILE: no PEM certificate found")
	}
	return pool, nil
}

// consumerName names this process in the consumer group.
func consumerName() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "worker"
	}
	return host + "-" + strconv.Itoa(os.Getpid())
}

// oldestSync is the earliest last-sync time over the blacklist sources that
// have synced at least once; zero when none has.
func oldestSync(st []blacklist.SourceStatus) time.Time {
	var oldest time.Time
	for _, s := range st {
		if s.LastSyncedAt.IsZero() {
			continue
		}
		if oldest.IsZero() || s.LastSyncedAt.Before(oldest) {
			oldest = s.LastSyncedAt
		}
	}
	return oldest
}

// every runs f each interval until ctx ends; the first run is after one interval.
func every(ctx context.Context, interval time.Duration, f func(context.Context)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			f(ctx)
		}
	}
}

// runWorker probes queued items until SIGINT/SIGTERM. On a signal it stops
// pulling, cancels the items in flight and leaves their entries for another
// worker to reclaim.
func runWorker(log *slog.Logger) int {
	cfg, err := config.LoadWorker()
	if err != nil {
		log.Error("config", "err", err)
		return 1
	}
	local, err := loadLocal(cfg)
	if err != nil {
		log.Error("config", "err", err)
		return 1
	}
	defer func() { _ = local.geo.Close() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ropts, err := redisOptions(cfg.RedisURL, cfg.RedisCAFile)
	if err != nil {
		// The error text never holds the URL, which may carry a password.
		log.Error("config", "err", err)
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

	feeds := &http.Client{Timeout: feedTimeout}
	bl := blacklist.NewRefresher(local.blSources, feeds)
	cl := cloud.NewRefresher(local.cloudSrcs, feeds)
	metrics.SetBlacklistSynced(func() time.Time { return oldestSync(bl.Status()) })
	syncBlacklists := func(ctx context.Context) {
		if err := bl.Refresh(ctx); err != nil {
			log.Warn("blacklist refresh", "err", err)
		}
		// Record the outcome even when the refresh ran out of time.
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), statusWriteTimeout)
		defer cancel()
		if err := pg.WriteBlacklistStatus(wctx, pool, local.blSources, bl.Status()); err != nil {
			log.Warn("blacklist status", "err", err)
		}
	}
	syncCloud := func(ctx context.Context) {
		if err := cl.Refresh(ctx); err != nil {
			log.Warn("cloud refresh", "err", err)
		}
	}
	// Probing waits for the first sync, so early rows are not rated on
	// empty blacklists or cloud ranges; a slow feed does not hold it forever.
	initCtx, cancelInit := context.WithTimeout(ctx, initialSyncLimit)
	var initWG sync.WaitGroup
	initWG.Add(2)
	go func() { defer initWG.Done(); syncBlacklists(initCtx) }()
	go func() { defer initWG.Done(); syncCloud(initCtx) }()
	initWG.Wait()
	cancelInit()
	if ctx.Err() != nil {
		return 0
	}

	var bg sync.WaitGroup
	bg.Add(3)
	go func() { defer bg.Done(); local.geo.Watch(ctx, geoWatchEvery) }()
	go func() { defer bg.Done(); every(ctx, blacklistEvery, syncBlacklists) }()
	go func() { defer bg.Done(); every(ctx, cloudEvery, syncCloud) }()
	defer bg.Wait()

	st := store.New(rdb, local.credentials)
	st.SetEnqueuer(queue.Enqueue(rdb))
	w := &queue.Worker{
		RDB:   rdb,
		Store: st,
		Env: &probe.Env{
			Guard:   local.guard,
			EchoURL: cfg.EchoURL, EchoURLV4: cfg.EchoURLV4, EchoURLV6: cfg.EchoURLV6,
			EchoServerName: cfg.EchoServerName,
			EchoRoots:      local.echoRoots,
			UserAgent:      cfg.UserAgent,
		},
		Intel: probe.Intel{
			Geo:       local.geo.Lookup,
			Type:      &iptype.Lists{Mobile: local.mobile, Hosting: local.hosting, Cloud: cl},
			Blacklist: func(ip netip.Addr) blacklist.Result { return bl.Current().Lookup(ip) },
		},
		Services:    pg.NewServices(pool),
		Throttle:    probe.NewRedisThrottle(rdb, cfg.ServiceProbesPerMinute),
		Slots:       queue.NewSlots(cfg.MaxInflight, cfg.MaxInflightPerCheck),
		Consumer:    consumerName(),
		ReclaimIdle: cfg.ReclaimIdle,
		Log:         log,
	}

	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metrics.Handler())
	srv := &http.Server{Addr: cfg.MetricsAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	srvErr := make(chan error, 1)
	go func() { srvErr <- srv.ListenAndServe() }()

	wctx, cancelWorker := context.WithCancel(ctx)
	defer cancelWorker()
	workerErr := make(chan error, 1)
	go func() { workerErr <- w.Run(wctx) }()
	log.Info("worker started", "consumer", w.Consumer, "metrics", cfg.MetricsAddr)

	code := 0
	select {
	case err := <-srvErr:
		log.Error("metrics server", "err", err)
		code = 1
		cancelWorker()
		if err := <-workerErr; err != nil && !errors.Is(err, context.Canceled) {
			log.Error("worker", "err", err)
		}
	case err := <-workerErr:
		if err != nil {
			log.Error("worker", "err", err)
			code = 1
		}
	}
	stop()
	sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("metrics shutdown", "err", err)
	}
	log.Info("worker stopped")
	return code
}
