package httpapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/httpapi"
)

func TestProblemJSON(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(d *httpapi.Deps) { d.Limits.ChecksPerHour = 3 })
	used := newID(t)
	resp, _ := e.create(used, map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	cases := []struct {
		name, method, path string
		body               any
		status             int
	}{
		{"unknown check", http.MethodGet, "/api/v1/checks/" + newID(t).String(), nil, 404},
		{"unknown stream", http.MethodGet, "/api/v1/checks/" + newID(t).String() + "/stream", nil, 404},
		{"bad id", http.MethodGet, "/api/v1/checks/123", nil, 422},
		{"bad id on stream", http.MethodGet, "/api/v1/checks/123/stream", nil, 422},
		{"validation", http.MethodPost, "/api/v1/checks/" + newID(t).String(), map[string]any{"timeoutSec": 0}, 422},
		{"malformed", http.MethodPost, "/api/v1/checks/" + newID(t).String(), "{", 400},
		{"exists", http.MethodPost, "/api/v1/checks/" + used.String(), map[string]any{"proxies": []string{"1.2.3.4:8080"}}, 409},
		{"started", http.MethodPost, "/api/v1/checks/" + used.String() + "/proxies", map[string]any{"proxies": []string{"1.2.3.4:8081"}}, 409},
		{"too large", http.MethodPost, "/api/v1/checks/" + newID(t).String(), `{"proxies":["` + strings.Repeat("a", 9<<20) + `"]}`, 413},
		{"no proxies", http.MethodPost, "/api/v1/checks/" + newID(t).String(), map[string]any{"proxies": []string{"junk"}}, 422},
		{"rate limited", http.MethodPost, "/api/v1/checks/" + newID(t).String(), map[string]any{"proxies": []string{"1.2.3.4:8080"}}, 429},
		{"unknown route", http.MethodGet, "/api/v1/nope", nil, 404},
		{"wrong method", http.MethodDelete, "/api/v1/checks/" + used.String(), nil, 405},
		{"not multipart", http.MethodPost, "/api/v1/checks/" + newID(t).String() + "/file", "x", 415},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp, data := e.do(c.method, c.path, c.body)
			assert.Equal(t, c.status, resp.StatusCode, "%s", data)
			assert.Equal(t, "application/problem+json", resp.Header.Get("Content-Type"))
			p := decode(t, data)
			assert.True(t, strings.HasPrefix(p["type"].(string), "urn:proxyprobe:problem:"), "%v", p["type"])
			assert.NotEmpty(t, p["title"])
			assert.EqualValues(t, c.status, p["status"])
		})
	}
}
