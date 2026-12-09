package main

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRunNoArgs(t *testing.T) {
	var out, errb bytes.Buffer
	assert.Equal(t, 2, run(nil, &out, &errb))
	assert.Contains(t, errb.String(), "usage: proxyprobe <api|worker|scheduler|echo|judge>")
}

func TestRunUnknown(t *testing.T) {
	var out, errb bytes.Buffer
	assert.Equal(t, 2, run([]string{"nope"}, &out, &errb))
}

func TestRunStubs(t *testing.T) {
	for _, cmd := range []string{"scheduler", "judge"} {
		t.Run(cmd, func(t *testing.T) {
			var out, errb bytes.Buffer
			assert.Equal(t, 2, run([]string{cmd}, &out, &errb))
			assert.Contains(t, errb.String(), "not implemented yet")
		})
	}
}

func TestRunEchoBadTrustedProxies(t *testing.T) {
	t.Setenv("ECHO_TRUSTED_PROXIES", "not-a-cidr")
	var out, errb bytes.Buffer
	assert.Equal(t, 1, run([]string{"echo"}, &out, &errb))
	assert.Contains(t, errb.String(), "not-a-cidr")
}

func TestRunHelp(t *testing.T) {
	for _, arg := range []string{"--help", "-help", "-h", "help"} {
		t.Run(arg, func(t *testing.T) {
			var out, errb bytes.Buffer
			assert.Equal(t, 0, run([]string{arg}, &out, &errb))
			assert.Contains(t, out.String(), "usage: proxyprobe <api|worker|scheduler|echo|judge>")
			assert.Empty(t, errb.String())
		})
	}
}

// clearWorkerEnv makes sure no worker setting leaks in from the environment.
func clearWorkerEnv(t *testing.T) {
	for _, k := range []string{"DATABASE_URL", "CREDENTIALS_KEY", "ECHO_URL", "ECHO_URL_V4", "ECHO_URL_V6", "REDIS_URL"} {
		t.Setenv(k, "")
	}
}

func TestRunWorkerMissingEnv(t *testing.T) {
	clearWorkerEnv(t)
	var out, errb bytes.Buffer
	assert.Equal(t, 1, run([]string{"worker"}, &out, &errb))
	assert.Contains(t, errb.String(), "DATABASE_URL")
}

func TestRunWorkerBadCredentialsKey(t *testing.T) {
	clearWorkerEnv(t)
	const key = "c2hvcnQta2V5LXRoYXQtbXVzdC1ub3QtbGVhaw=="
	t.Setenv("DATABASE_URL", "postgres://u:p@127.0.0.1:1/db")
	t.Setenv("CREDENTIALS_KEY", key)
	t.Setenv("ECHO_URL", "https://echo.example.invalid/")
	t.Setenv("ECHO_URL_V4", "https://v4.echo.example.invalid/")
	t.Setenv("ECHO_URL_V6", "https://v6.echo.example.invalid/")
	var out, errb bytes.Buffer
	assert.Equal(t, 1, run([]string{"worker"}, &out, &errb))
	assert.Contains(t, errb.String(), "secret")
	assert.NotContains(t, errb.String(), key, "the key is never logged")
}

func TestRunAPIMissingEnv(t *testing.T) {
	clearWorkerEnv(t)
	var out, errb bytes.Buffer
	assert.Equal(t, 1, run([]string{"api"}, &out, &errb))
	assert.Contains(t, errb.String(), "DATABASE_URL")
}

func TestRunAPIBadCredentialsKey(t *testing.T) {
	clearWorkerEnv(t)
	const key = "c2hvcnQta2V5LXRoYXQtbXVzdC1ub3QtbGVhaw=="
	t.Setenv("DATABASE_URL", "postgres://u:p@127.0.0.1:1/db")
	t.Setenv("CREDENTIALS_KEY", key)
	var out, errb bytes.Buffer
	assert.Equal(t, 1, run([]string{"api"}, &out, &errb))
	assert.Contains(t, errb.String(), "secret")
	assert.NotContains(t, errb.String(), key, "the key is never logged")
}

func TestRunAPIBadTrustedProxies(t *testing.T) {
	clearWorkerEnv(t)
	t.Setenv("DATABASE_URL", "postgres://u:p@127.0.0.1:1/db")
	t.Setenv("CREDENTIALS_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	t.Setenv("API_TRUSTED_PROXIES", "not-a-cidr")
	var out, errb bytes.Buffer
	assert.Equal(t, 1, run([]string{"api"}, &out, &errb))
	assert.Contains(t, errb.String(), "not-a-cidr")
}
