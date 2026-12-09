package probe

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"time"

	"github.com/go-redis/redis_rate/v10"
	"github.com/redis/go-redis/v9"

	"proxyprobe/internal/store/pg"
)

// serviceReadCap bounds how much of a service response body is inspected.
const serviceReadCap = 8192

// Browser-like headers: services serve consent or bot walls to bare clients.
const (
	serviceUserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	serviceAccept    = "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8"
)

// ServiceResult is the outcome of one service reachability probe.
type ServiceResult struct {
	Code        string
	OK          bool
	LatencyMs   int
	Status      int
	HTTPVersion string
	BytesRead   int
	Err         *ErrorInfo
}

// Throttle paces probes per service; a nil Throttle means unlimited.
type Throttle interface {
	Wait(ctx context.Context, service string) error
}

// ProbeService fetches svc.ProbeURL through t and reports whether it answered
// HTTP 200 with svc.Marker in the first 8 KiB of the decompressed body.
func (e *Env) ProbeService(ctx context.Context, t Target, svc pg.ServiceTarget, useHTTP2 bool, th Throttle) (res ServiceResult) {
	res.Code = svc.Code
	if th != nil {
		if err := th.Wait(ctx, svc.Code); err != nil {
			ei := ErrorFor(Classify(ctx, err))
			res.Err = &ei
			return res
		}
	}
	start := time.Now()
	defer func() { res.LatencyMs = int(time.Since(start).Milliseconds()) }()

	fail := func(err error) ServiceResult {
		ei := ErrorFor(Classify(ctx, err))
		res.Err = &ei
		return res
	}

	// No ServerName: SNI and verification follow the probe URL's host.
	client := e.NewClient(t, useHTTP2, &tls.Config{RootCAs: e.EchoRoots})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, svc.ProbeURL, nil)
	if err != nil {
		return fail(err)
	}
	req.Header.Set("User-Agent", serviceUserAgent)
	req.Header.Set("Accept", serviceAccept)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	req.Header.Set("Accept-Encoding", "gzip")

	resp, err := client.Do(req)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = resp.Body.Close() }()
	res.Status = resp.StatusCode
	res.HTTPVersion = resp.Proto

	var body io.Reader = resp.Body
	if resp.Header.Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(resp.Body)
		if err != nil {
			return fail(err)
		}
		body = zr
	}

	found, n, err := readUntilMarker(body, []byte(svc.Marker))
	res.BytesRead = n
	if err != nil {
		return fail(err)
	}
	res.OK = resp.StatusCode == http.StatusOK && found
	return res
}

// readUntilMarker reads at most serviceReadCap bytes from r, stopping as soon
// as marker appears, and reports whether it was found and how much was read.
func readUntilMarker(r io.Reader, marker []byte) (found bool, n int, err error) {
	buf := make([]byte, 0, serviceReadCap)
	chunk := make([]byte, 2048)
	for len(buf) < serviceReadCap {
		want := min(len(chunk), serviceReadCap-len(buf))
		m, rerr := r.Read(chunk[:want])
		buf = append(buf, chunk[:m]...)
		if bytes.Contains(buf, marker) {
			return true, len(buf), nil
		}
		if rerr == io.EOF {
			return false, len(buf), nil
		}
		if rerr != nil {
			return false, len(buf), rerr
		}
	}
	return false, len(buf), nil
}

type redisThrottle struct {
	lim       *redis_rate.Limiter
	perMinute int
}

// NewRedisThrottle limits each service to perMinute probes per minute across
// all workers. It returns nil (unlimited) when perMinute is 0.
func NewRedisThrottle(rdb *redis.Client, perMinute int) Throttle {
	if perMinute <= 0 {
		return nil
	}
	return &redisThrottle{lim: redis_rate.NewLimiter(rdb), perMinute: perMinute}
}

// Wait blocks until service may be probed, or ctx ends.
func (r *redisThrottle) Wait(ctx context.Context, service string) error {
	for {
		res, err := r.lim.Allow(ctx, "svc:"+service, redis_rate.PerMinute(r.perMinute))
		if err != nil {
			return err
		}
		if res.Allowed > 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(res.RetryAfter):
		}
	}
}
