package httpapi_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/fetch"
	"proxyprobe/internal/httpapi"
	"proxyprobe/internal/store/pg"
	"proxyprobe/internal/testutil/pgtest"
)

func TestCreateLifecycle(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := newID(t)
	base := "/api/v1/checks/" + id.String()

	resp, body := e.create(id, map[string]any{
		"proxies": []string{"user:secret@1.2.3.4:8080", "socks5://[2001:db8::1]:1080", "junk"},
		"start":   false, "mode": "custom", "services": []string{"x", "google"}, "timeoutSec": 20,
		"useHttp2": true, "locale": "de",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%v", body)
	assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))
	assert.Equal(t, id.String(), body["checkId"])
	assert.Equal(t, "pending", body["status"])
	assert.EqualValues(t, 2, body["accepted"])
	assert.EqualValues(t, 0, body["skipped"])
	assert.Equal(t, []any{"junk"}, body["invalid"])
	assert.EqualValues(t, 1, body["invalidCount"])
	assert.EqualValues(t, 30000, body["limit"])
	assert.Equal(t, "/results/"+id.String(), body["resultsUrl"])
	exp, err := time.Parse(time.RFC3339, body["expiresAt"].(string))
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(30*time.Minute), exp, time.Minute)

	resp, data := e.do(http.MethodPost, base+"/proxies", map[string]any{"proxies": []string{"1.2.3.4:8080", "5.6.7.8:3128", "nope"}})
	require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
	add := decode(t, data)
	assert.EqualValues(t, 2, add["accepted"], "1.2.3.4:8080 without credentials is a different proxy")
	assert.EqualValues(t, 0, add["skipped"])
	assert.Equal(t, []any{"nope"}, add["invalid"])
	assert.EqualValues(t, 1, add["invalidCount"])
	assert.EqualValues(t, 30000, add["limit"])

	resp, data = e.do(http.MethodPost, base+"/proxies", map[string]any{"proxies": []string{"5.6.7.8:3128"}})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.EqualValues(t, 0, decode(t, data)["accepted"], "duplicates are ignored")

	resp, data = e.do(http.MethodPost, base+"/start", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
	assert.Equal(t, map[string]any{"status": "running"}, decode(t, data))
	assert.Len(t, e.enq.Items(id), 4)

	resp, data = e.do(http.MethodPost, base+"/start", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode, "start is idempotent while running")
	assert.Equal(t, map[string]any{"status": "running"}, decode(t, data))

	resp, data = e.do(http.MethodPost, base+"/proxies", map[string]any{"proxies": []string{"9.9.9.9:80"}})
	p := requireProblem(t, resp, data, http.StatusConflict, "check-started")
	assert.Equal(t, "Check already started", p["title"])

	resp, data = e.do(http.MethodGet, base, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
	got := decode(t, data)
	for _, k := range []string{"createdAt", "expiresAt"} {
		_, err := time.Parse(time.RFC3339, got[k].(string))
		require.NoError(t, err, k)
		delete(got, k)
	}
	assert.Equal(t, map[string]any{
		"checkId": id.String(), "mode": "custom", "services": []any{"google", "x"},
		"timeoutSec": 20.0, "useHttp2": true, "publish": false, "status": "running",
		"run": 1.0, "total": 4.0, "checked": 0.0, "alive": 0.0, "rated": 0.0,
	}, got)
	assert.NotContains(t, string(data), "secret")
}

func TestCreateDefaults(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := newID(t)
	resp, body := e.create(id, map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%v", body)
	assert.Equal(t, "running", body["status"], "start defaults to true")
	assert.Equal(t, []any{}, body["invalid"], "an empty list is [] not null")

	meta, err := e.st.Get(context.Background(), id)
	require.NoError(t, err)
	assert.EqualValues(t, "full", meta.Mode)
	assert.Equal(t, 10, meta.TimeoutSec)
	assert.False(t, meta.UseHTTP2)
	assert.False(t, meta.Publish)
	assert.Equal(t, "en", meta.Locale)
	assert.Equal(t, "paste", meta.Source)
	assert.Equal(t, []string{"google", "instagram", "x"}, meta.Services, "full mode probes every enabled service")
	assert.Len(t, meta.ClientIPHash, 64)

	id = newID(t)
	resp, _ = e.create(id, map[string]any{"proxies": []string{"1.2.3.4:8080"}, "mode": "light", "services": []string{"google"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	resp, data := e.do(http.MethodGet, "/api/v1/checks/"+id.String(), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, []any{}, decode(t, data)["services"], "light checks list no services, as [] not null")
}

func TestCreateValidation(t *testing.T) {
	t.Parallel()
	pool := pgtest.Start(t)
	e := newEnv(t, func(d *httpapi.Deps) { d.Services = pg.NewServices(pool) })
	ok := []string{"1.2.3.4:8080"}
	cases := []struct {
		name   string
		id     string
		body   map[string]any
		fields []string
	}{
		{"v4 uuid", uuid.NewString(), map[string]any{"proxies": ok}, []string{"checkId"}},
		{"not a uuid", "nope", map[string]any{"proxies": ok}, []string{"checkId"}},
		{"timeout zero", "", map[string]any{"proxies": ok, "timeoutSec": 0}, []string{"timeoutSec"}},
		{"timeout too big", "", map[string]any{"proxies": ok, "timeoutSec": 61}, []string{"timeoutSec"}},
		{"unknown mode", "", map[string]any{"proxies": ok, "mode": "turbo"}, []string{"mode"}},
		{"custom without services", "", map[string]any{"proxies": ok, "mode": "custom"}, []string{"services"}},
		{"custom with empty services", "", map[string]any{"proxies": ok, "mode": "custom", "services": []string{}}, []string{"services"}},
		{"unknown service", "", map[string]any{"proxies": ok, "mode": "custom", "services": []string{"google", "myspace"}}, []string{"services"}},
		{"both sources", "", map[string]any{"proxies": ok, "sourceUrl": "https://example.com/list.txt"}, []string{"sourceUrl"}},
		{"no source", "", map[string]any{"mode": "full"}, []string{"proxies"}},
		{"bad url scheme", "", map[string]any{"sourceUrl": "ftp://example.com/list.txt"}, []string{"sourceUrl"}},
		{"bad locale", "", map[string]any{"proxies": ok, "locale": "english please"}, []string{"locale"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id := c.id
			if id == "" {
				id = newID(t).String()
			}
			resp, data := e.do(http.MethodPost, "/api/v1/checks/"+id, c.body)
			p := requireProblem(t, resp, data, http.StatusUnprocessableEntity, "validation")
			assert.Equal(t, c.fields, fieldErrors(p))
		})
	}

	t.Run("custom with known services", func(t *testing.T) {
		id := newID(t)
		resp, body := e.create(id, map[string]any{"proxies": ok, "mode": "custom", "services": []string{"youtube", "google"}})
		require.Equal(t, http.StatusCreated, resp.StatusCode, "%v", body)
		meta, err := e.st.Get(context.Background(), id)
		require.NoError(t, err)
		assert.Equal(t, []string{"google", "youtube"}, meta.Services, "kept in catalogue order")
	})

	t.Run("malformed json", func(t *testing.T) {
		resp, data := e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), `{"proxies": [`)
		requireProblem(t, resp, data, http.StatusBadRequest, "malformed-request")
	})
	t.Run("wrong json type", func(t *testing.T) {
		resp, data := e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), `{"proxies": "1.2.3.4:8080"}`)
		p := requireProblem(t, resp, data, http.StatusUnprocessableEntity, "validation")
		assert.Equal(t, []string{"proxies"}, fieldErrors(p))
	})
}

func TestListServices(t *testing.T) {
	t.Parallel()
	pool := pgtest.Start(t)
	e := newEnv(t, func(d *httpapi.Deps) { d.Services = pg.NewServices(pool) })
	resp, data := e.do(http.MethodGet, "/api/v1/services", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))
	assert.JSONEq(t, `[
		{"code":"facebook","displayName":"Facebook"},{"code":"google","displayName":"Google"},
		{"code":"instagram","displayName":"Instagram"},{"code":"pinterest","displayName":"Pinterest"},
		{"code":"spotify","displayName":"Spotify"},{"code":"tiktok","displayName":"TikTok"},
		{"code":"twitch","displayName":"Twitch"},{"code":"vk","displayName":"VK"},
		{"code":"x","displayName":"X"},{"code":"yandex","displayName":"Yandex"},
		{"code":"youtube","displayName":"YouTube"}]`, string(data))

	empty := newEnv(t, func(d *httpapi.Deps) { d.Services = staticCatalog(nil) })
	resp, data = empty.do(http.MethodGet, "/api/v1/services", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "[]", strings.TrimSpace(string(data)))
}

func TestCreateEmpty(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := newID(t)
	resp, data := e.do(http.MethodPost, "/api/v1/checks/"+id.String(), map[string]any{"proxies": []string{"junk", "more junk"}, "start": true})
	requireProblem(t, resp, data, http.StatusUnprocessableEntity, "no-valid-proxies")

	resp, body := e.create(id, map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode, "the id stays free: %v", body)
	assert.Equal(t, "running", body["status"])

	id = newID(t)
	resp, body = e.create(id, map[string]any{"proxies": []string{"junk"}, "start": false})
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%v", body)
	assert.EqualValues(t, 0, body["accepted"])
	assert.EqualValues(t, 1, body["invalidCount"])
	assert.Equal(t, "pending", body["status"])

	resp, data = e.do(http.MethodPost, "/api/v1/checks/"+id.String()+"/start", nil)
	requireProblem(t, resp, data, http.StatusUnprocessableEntity, "no-valid-proxies")
}

func TestInvalidListCapped(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	lines := make([]string, 0, 1500)
	lines = append(lines, "user:hunter2@"+strings.Repeat("a", 300))
	for len(lines) < 1500 {
		lines = append(lines, "junk line")
	}
	resp, body := e.create(newID(t), map[string]any{"proxies": lines, "start": false})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	assert.EqualValues(t, 1500, body["invalidCount"])
	inv := body["invalid"].([]any)
	require.Len(t, inv, 1000)
	assert.Len(t, inv[0], 200)
}

func TestCreateDuplicate(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := newID(t)
	resp, _ := e.create(id, map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	resp, data := e.do(http.MethodPost, "/api/v1/checks/"+id.String(), map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	requireProblem(t, resp, data, http.StatusConflict, "check-exists")
}

func TestGetStates(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	resp, data := e.do(http.MethodGet, "/api/v1/checks/"+newID(t).String(), nil)
	requireProblem(t, resp, data, http.StatusNotFound, "check-not-found")

	id := newID(t)
	resp, _ = e.create(id, map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	e.clock.Advance(31 * time.Minute)
	base := "/api/v1/checks/" + id.String()
	for _, r := range []struct{ method, path string }{
		{http.MethodGet, base}, {http.MethodPost, base + "/start"}, {http.MethodPost, base + "/recheck"},
		{http.MethodGet, base + "/stream"},
	} {
		resp, data = e.do(r.method, r.path, nil)
		requireProblem(t, resp, data, http.StatusGone, "check-expired")
	}
	resp, data = e.do(http.MethodPost, base+"/proxies", map[string]any{"proxies": []string{"5.6.7.8:80"}})
	requireProblem(t, resp, data, http.StatusGone, "check-expired")
}

func TestRecheckStates(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := newID(t)
	base := "/api/v1/checks/" + id.String()
	resp, _ := e.create(id, map[string]any{"proxies": []string{"1.2.3.4:8080"}, "start": false})
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	resp, data := e.do(http.MethodPost, base+"/recheck", nil)
	requireProblem(t, resp, data, http.StatusConflict, "check-state")

	resp, _ = e.do(http.MethodPost, base+"/start", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp, data = e.do(http.MethodPost, base+"/recheck", nil)
	requireProblem(t, resp, data, http.StatusConflict, "check-state")

	e.applyRow(id, e.enq.Items(id)[0], 1, "done")
	resp, data = e.do(http.MethodPost, base+"/recheck", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode, "%s", data)
	assert.Equal(t, map[string]any{"status": "running", "run": 2.0}, decode(t, data))

	resp, data = e.do(http.MethodPost, base+"/recheck", nil)
	requireProblem(t, resp, data, http.StatusConflict, "check-state")

	resp, data = e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String()+"/recheck", nil)
	requireProblem(t, resp, data, http.StatusNotFound, "check-not-found")
}

func TestStartDone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := newID(t)
	resp, _ := e.create(id, map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	e.applyRow(id, e.enq.Items(id)[0], 1, "done")
	resp, data := e.do(http.MethodPost, "/api/v1/checks/"+id.String()+"/start", nil)
	requireProblem(t, resp, data, http.StatusConflict, "check-state")
}

// multipartBody builds a file upload with the given settings fields.
func multipartBody(t *testing.T, content []byte, fields map[string][]string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, vs := range fields {
		for _, v := range vs {
			require.NoError(t, mw.WriteField(k, v))
		}
	}
	fw, err := mw.CreateFormFile("file", "list.txt")
	require.NoError(t, err)
	_, err = fw.Write(content)
	require.NoError(t, err)
	require.NoError(t, mw.Close())
	return &buf, mw.FormDataContentType()
}

func (e *env) upload(id uuid.UUID, body *bytes.Buffer, ctype string) (*http.Response, []byte) {
	e.t.Helper()
	return e.do(http.MethodPost, "/api/v1/checks/"+id.String()+"/file", body.Bytes(), "Content-Type", ctype)
}

func TestFileUpload(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	id := newID(t)
	body, ctype := multipartBody(t, []byte("\ufeff1.2.3.4:8080\r\nsocks5://5.6.7.8:1080\r\nbad\r\n"), map[string][]string{
		"mode": {"custom"}, "services": {"x", "google"}, "timeoutSec": {"30"}, "useHttp2": {"true"}, "publish": {"false"}, "locale": {"fr"},
		"comment": {strings.Repeat("unknown fields are ignored ", 100)},
	})
	resp, data := e.upload(id, body, ctype)
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", data)
	got := decode(t, data)
	assert.Equal(t, "running", got["status"], "file creates always start")
	assert.EqualValues(t, 2, got["accepted"])
	assert.Equal(t, []any{"bad"}, got["invalid"])
	meta, err := e.st.Get(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, "file", meta.Source)
	assert.Equal(t, []string{"google", "x"}, meta.Services)
	assert.Equal(t, 30, meta.TimeoutSec)
	assert.True(t, meta.UseHTTP2)
	assert.Equal(t, "fr", meta.Locale)

	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 100)...)
	body, ctype = multipartBody(t, png, nil)
	resp, data = e.upload(newID(t), body, ctype)
	requireProblem(t, resp, data, http.StatusUnprocessableEntity, "invalid-file")

	big := bytes.Repeat([]byte("1.2.3.4:8080\n"), fetch.MaxBytes/13+1)[:fetch.MaxBytes+1]
	body, ctype = multipartBody(t, big, nil)
	resp, data = e.upload(newID(t), body, ctype)
	requireProblem(t, resp, data, http.StatusRequestEntityTooLarge, "too-large")

	body, ctype = multipartBody(t, []byte("junk\n"), nil)
	resp, data = e.upload(newID(t), body, ctype)
	requireProblem(t, resp, data, http.StatusUnprocessableEntity, "no-valid-proxies")

	body, ctype = multipartBody(t, []byte("1.2.3.4:8080\n"), map[string][]string{"timeoutSec": {"0"}})
	resp, data = e.upload(newID(t), body, ctype)
	p := requireProblem(t, resp, data, http.StatusUnprocessableEntity, "validation")
	assert.Equal(t, []string{"timeoutSec"}, fieldErrors(p))

	var noFile bytes.Buffer
	mw := multipart.NewWriter(&noFile)
	require.NoError(t, mw.WriteField("mode", "light"))
	require.NoError(t, mw.Close())
	resp, data = e.upload(newID(t), &noFile, mw.FormDataContentType())
	p = requireProblem(t, resp, data, http.StatusUnprocessableEntity, "validation")
	assert.Equal(t, []string{"file"}, fieldErrors(p))

	resp, data = e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String()+"/file", map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	requireProblem(t, resp, data, http.StatusUnsupportedMediaType, "unsupported-media-type")
}

func TestBodyTooLarge(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	big := `{"proxies":["` + strings.Repeat("a", 8<<20) + `"]}`
	resp, data := e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), big)
	requireProblem(t, resp, data, http.StatusRequestEntityTooLarge, "too-large")
}

func TestSourceURLHTML(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list.txt":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("1.2.3.4:8080\n5.6.7.8:1080\nbad\n"))
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><body>1.2.3.4:8080</body></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(src.Close)

	resp, data := e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), map[string]any{"sourceUrl": src.URL + "/page"})
	p := requireProblem(t, resp, data, http.StatusUnprocessableEntity, "invalid-content")
	assert.Equal(t, "URL returned invalid content (HTML/JSON instead of proxy list)", p["detail"])

	resp, data = e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), map[string]any{"sourceUrl": src.URL + "/missing"})
	p = requireProblem(t, resp, data, http.StatusUnprocessableEntity, "fetch-failed")
	assert.Equal(t, "Could not fetch the URL", p["detail"])

	id := newID(t)
	resp, body := e.create(id, map[string]any{"sourceUrl": src.URL + "/list.txt", "proxies": nil})
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%v", body)
	assert.EqualValues(t, 2, body["accepted"])
	assert.Equal(t, "running", body["status"])
	meta, err := e.st.Get(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, "url", meta.Source)
}

func TestUnavailable(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	require.NoError(t, e.rdb.Close())
	resp, data := e.do(http.MethodGet, "/api/v1/checks/"+newID(t).String(), nil)
	p := requireProblem(t, resp, data, http.StatusServiceUnavailable, "unavailable")
	assert.NotContains(t, p["detail"], "redis")
	resp, data = e.do(http.MethodPost, "/api/v1/checks/"+newID(t).String(), map[string]any{"proxies": []string{"1.2.3.4:8080"}})
	requireProblem(t, resp, data, http.StatusServiceUnavailable, "unavailable")
}
