package httpapi_test

import (
	"net/http"
	"net/netip"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/httpapi"
)

func TestRateLimitZeroUnlimited(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for i := range 50 {
		resp, body := e.create(newID(t), map[string]any{"proxies": []string{"1.2.3.4:8080"}})
		require.Equal(t, http.StatusCreated, resp.StatusCode, "create %d: %v", i, body)
	}
	keys, err := e.rdb.Keys(t.Context(), "*rl:*").Result()
	require.NoError(t, err)
	assert.Empty(t, keys, "a zero limit never touches the limiter")
}

func requireRateLimited(t *testing.T, resp *http.Response, data []byte) {
	t.Helper()
	requireProblem(t, resp, data, http.StatusTooManyRequests, "rate-limited")
	ra, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	require.NoError(t, err, "Retry-After is whole seconds")
	assert.GreaterOrEqual(t, ra, 1)
}

func TestRateLimitChecks(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(d *httpapi.Deps) { d.Limits.ChecksPerHour = 2 })
	for range 2 {
		resp, body := e.create(newID(t), map[string]any{"proxies": []string{"1.2.3.4:8080"}})
		require.Equal(t, http.StatusCreated, resp.StatusCode, "%v", body)
	}
	resp, data := e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	requireRateLimited(t, resp, data)
}

func TestRateLimitProxies(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(d *httpapi.Deps) { d.Limits.ProxiesPerDay = 3 })
	id := newID(t)
	resp, body := e.create(id, map[string]any{"proxies": []string{"1.1.1.1:80", "2.2.2.2:80"}, "start": false})
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%v", body)
	resp, data := e.do(http.MethodPost, "/api/v1/checks/"+id.String()+"/proxies", map[string]any{"proxies": []string{"3.3.3.3:80", "4.4.4.4:80"}})
	requireRateLimited(t, resp, data)
	resp, data = e.do(http.MethodPost, "/api/v1/checks/"+id.String()+"/proxies", map[string]any{"proxies": []string{"3.3.3.3:80"}})
	require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)

	resp, data = e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	requireRateLimited(t, resp, data)

	more := make([]string, 4)
	for i := range more {
		more[i] = "9.9.9." + strconv.Itoa(i+1) + ":80"
	}
	other := newEnv(t, func(d *httpapi.Deps) { d.Limits.ProxiesPerDay = 3 })
	resp, data = other.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), map[string]any{"proxies": more})
	requireRateLimited(t, resp, data)
}

func TestRateLimitURLFetches(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(d *httpapi.Deps) { d.Limits.URLFetchesPerHour = 1 })
	// The URL fails to fetch, which still counts.
	resp, data := e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), map[string]any{"sourceUrl": "http://127.0.0.1:1/list.txt"})
	requireProblem(t, resp, data, http.StatusUnprocessableEntity, "fetch-failed")
	resp, data = e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), map[string]any{"sourceUrl": "http://127.0.0.1:1/list.txt"})
	requireRateLimited(t, resp, data)
	resp, body := e.create(newID(t), map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode, "pasted lists are not URL fetches: %v", body)
}

func TestRateLimitTrustedXFF(t *testing.T) {
	t.Parallel()
	trusted := newEnv(t, func(d *httpapi.Deps) {
		d.Limits.ChecksPerHour = 1
		d.Trusted = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	})
	body := map[string]any{"proxies": []string{"1.2.3.4:8080"}}
	resp, got := trusted.create(newID(t), body, "X-Forwarded-For", "198.51.100.1")
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%v", got)
	resp, got = trusted.create(newID(t), body, "X-Forwarded-For", "198.51.100.2")
	require.Equal(t, http.StatusCreated, resp.StatusCode, "a different client has its own budget: %v", got)
	resp, data := trusted.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), body, "X-Forwarded-For", "198.51.100.1")
	requireRateLimited(t, resp, data)

	direct := newEnv(t, func(d *httpapi.Deps) { d.Limits.ChecksPerHour = 1 })
	resp, got = direct.create(newID(t), body, "X-Forwarded-For", "198.51.100.1")
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%v", got)
	resp, data = direct.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), body, "X-Forwarded-For", "198.51.100.2")
	requireRateLimited(t, resp, data)
}

func TestRateLimitDuplicateCreateIsFree(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(d *httpapi.Deps) { d.Limits.ChecksPerHour = 2; d.Limits.ProxiesPerDay = 2 })
	id := newID(t)
	body := map[string]any{"proxies": []string{"1.2.3.4:8080"}}
	resp, got := e.create(id, body)
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%v", got)
	for range 3 {
		resp, data := e.do(http.MethodPost, "/api/v1/checks/"+id.String(), body)
		requireProblem(t, resp, data, http.StatusConflict, "check-exists")
	}
	resp, got = e.create(newID(t), body)
	require.Equal(t, http.StatusCreated, resp.StatusCode, "a retried create spends no budget: %v", got)
}

func TestRateLimitAddAfterStartIsFree(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(d *httpapi.Deps) { d.Limits.ProxiesPerDay = 2 })
	id := newID(t)
	resp, got := e.create(id, map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%v", got)
	for range 3 {
		resp, data := e.do(http.MethodPost, "/api/v1/checks/"+id.String()+"/proxies", map[string]any{"proxies": []string{"5.6.7.8:80"}})
		requireProblem(t, resp, data, http.StatusConflict, "check-started")
	}
	resp, data := e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String()+"/proxies", map[string]any{"proxies": []string{"5.6.7.8:80"}})
	requireProblem(t, resp, data, http.StatusNotFound, "check-not-found")
	resp, got = e.create(newID(t), map[string]any{"proxies": []string{"9.9.9.9:80"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode, "rejected adds spend no budget: %v", got)
}

func TestRateLimitURLRejectionKeepsCheckBudget(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(d *httpapi.Deps) { d.Limits.ChecksPerHour = 2; d.Limits.URLFetchesPerHour = 1 })
	url := map[string]any{"sourceUrl": "http://127.0.0.1:1/list.txt"}
	resp, data := e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), url)
	requireProblem(t, resp, data, http.StatusUnprocessableEntity, "fetch-failed")
	resp, data = e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), url)
	requireRateLimited(t, resp, data)
	resp, got := e.create(newID(t), map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode, "a URL rejection spends no check: %v", got)
}

func TestRateLimitIPv6PerSlash64(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(d *httpapi.Deps) {
		d.Limits.ChecksPerHour = 1
		d.Trusted = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	})
	body := map[string]any{"proxies": []string{"1.2.3.4:8080"}}
	resp, got := e.create(newID(t), body, "X-Forwarded-For", "2001:db8:1:2::1")
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%v", got)
	resp, data := e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), body, "X-Forwarded-For", "2001:db8:1:2:aaaa:bbbb:cccc:dddd")
	requireRateLimited(t, resp, data)
	resp, got = e.create(newID(t), body, "X-Forwarded-For", "2001:db8:1:3::1")
	require.Equal(t, http.StatusCreated, resp.StatusCode, "another /64 has its own budget: %v", got)
}

// doneCheck creates a check of the given proxies and finishes every item.
func (e *env) doneCheck(proxies ...string) string {
	e.t.Helper()
	id := newID(e.t)
	resp, got := e.create(id, map[string]any{"proxies": proxies})
	require.Equal(e.t, http.StatusCreated, resp.StatusCode, "%v", got)
	for _, it := range e.enq.Items(id) {
		e.applyRow(id, it, 1, "done")
	}
	return "/api/v1/checks/" + id.String()
}

func TestRateLimitRecheck(t *testing.T) {
	t.Parallel()
	t.Run("checks", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t, func(d *httpapi.Deps) { d.Limits.ChecksPerHour = 1 })
		base := e.doneCheck("1.2.3.4:8080")
		resp, data := e.do(http.MethodPost, base+"/recheck", nil)
		requireRateLimited(t, resp, data)
		resp, data = e.do(http.MethodGet, base, nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
		assert.Equal(t, "done", decode(t, data)["status"], "a refused recheck leaves the check alone")
	})
	t.Run("proxies", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t, func(d *httpapi.Deps) { d.Limits.ProxiesPerDay = 3 })
		base := e.doneCheck("1.1.1.1:80", "2.2.2.2:80")
		resp, data := e.do(http.MethodPost, base+"/recheck", nil)
		requireRateLimited(t, resp, data)
		resp, data = e.do(http.MethodGet, base, nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
		assert.Equal(t, "done", decode(t, data)["status"])
	})
	t.Run("within budget", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t, func(d *httpapi.Deps) { d.Limits.ChecksPerHour = 2; d.Limits.ProxiesPerDay = 4 })
		base := e.doneCheck("1.1.1.1:80", "2.2.2.2:80")
		resp, data := e.do(http.MethodPost, base+"/recheck", nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
		resp, data = e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), map[string]any{"proxies": []string{"3.3.3.3:80"}})
		requireRateLimited(t, resp, data)
	})
	t.Run("refused recheck is free", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t, func(d *httpapi.Deps) { d.Limits.ChecksPerHour = 2 })
		id := newID(t)
		resp, got := e.create(id, map[string]any{"proxies": []string{"1.2.3.4:8080"}})
		require.Equal(t, http.StatusCreated, resp.StatusCode, "%v", got)
		for range 3 {
			resp, data := e.do(http.MethodPost, "/api/v1/checks/"+id.String()+"/recheck", nil)
			requireProblem(t, resp, data, http.StatusConflict, "check-state")
		}
		resp, got = e.create(newID(t), map[string]any{"proxies": []string{"1.2.3.4:8080"}})
		require.Equal(t, http.StatusCreated, resp.StatusCode, "a recheck of a running check spends nothing: %v", got)
	})
}
