package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfigDefaults(t *testing.T) {
	t.Setenv("ECHO_ADDR", "")
	t.Setenv("ECHO_TRUSTED_PROXIES", "")
	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, ":8080", cfg.EchoAddr)
	assert.Empty(t, cfg.EchoTrustedProxies, "no proxy is trusted unless configured")
}

func TestConfigEnv(t *testing.T) {
	t.Setenv("ECHO_ADDR", ":9999")
	t.Setenv("ECHO_TRUSTED_PROXIES", "10.0.0.1/32,fd00::1/128")
	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, ":9999", cfg.EchoAddr)
	assert.Equal(t, []string{"10.0.0.1/32", "fd00::1/128"}, cfg.EchoTrustedProxies)
}

func setRequired(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgres://u:p@localhost/db")
	t.Setenv("CREDENTIALS_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	t.Setenv("ECHO_URL", "https://echo.example.invalid/")
	t.Setenv("ECHO_URL_V4", "https://v4.echo.example.invalid/")
	t.Setenv("ECHO_URL_V6", "https://v6.echo.example.invalid/")
}

func TestLoadAPIDefaults(t *testing.T) {
	setRequired(t)
	c, err := LoadAPI()
	require.NoError(t, err)
	assert.Equal(t, "redis://localhost:6379/0", c.RedisURL)
	assert.Equal(t, []uint16{25}, c.DeniedPorts)
	assert.Equal(t, "ProxyProbe/0.1 (+abuse@example.invalid)", c.UserAgent)
	assert.Equal(t, ":9090", c.MetricsAddr)
	assert.Equal(t, ":8081", c.Addr)
	assert.Empty(t, c.TrustedProxies)
	assert.Zero(t, c.ChecksPerHour)
	assert.Zero(t, c.ProxiesPerDay)
	assert.Zero(t, c.URLFetchesPerHour)
}

func TestLoadAPIMissingRequired(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("CREDENTIALS_KEY", "")
	_, err := LoadAPI()
	assert.Error(t, err)
}

func TestLoadWorkerDefaults(t *testing.T) {
	setRequired(t)
	c, err := LoadWorker()
	require.NoError(t, err)
	assert.Equal(t, []uint16{25}, c.DeniedPorts)
	assert.Equal(t, 5000, c.MaxInflight)
	assert.Equal(t, 5000, c.MaxInflightPerCheck)
	assert.Equal(t, 5*time.Minute, c.ReclaimIdle)
	assert.Equal(t, "https://echo.example.invalid/", c.EchoURL)
	assert.Empty(t, c.EchoServerName)
	assert.Empty(t, c.EchoCAFile)
	assert.Equal(t, "/usr/share/GeoIP/GeoLite2-City.mmdb", c.GeoCityPath)
	assert.Equal(t, "/usr/share/GeoIP/GeoLite2-ASN.mmdb", c.GeoASNPath)
	assert.Equal(t, "data/blacklists.yaml", c.BlacklistSources)
	assert.Equal(t, "data/cloud_ranges.yaml", c.CloudSources)
	assert.Equal(t, "data/mobile_asns.yaml", c.MobileASNs)
	assert.Equal(t, "data/hosting_asns.yaml", c.HostingASNs)
	assert.Zero(t, c.ServiceProbesPerMinute)
}

func TestLoadWorkerMissingEcho(t *testing.T) {
	setRequired(t)
	t.Setenv("ECHO_URL", "")
	_, err := LoadWorker()
	assert.Error(t, err)
}

func TestCheckTTLOverrideNeedsTestFlag(t *testing.T) {
	setRequired(t)
	t.Setenv("CHECK_TTL_OVERRIDE", "5s")

	t.Setenv("PROXYPROBE_TEST", "1")
	c, err := LoadAPI()
	require.NoError(t, err)
	assert.Equal(t, 5*time.Second, c.CheckTTL(), "honoured in a test environment")

	t.Setenv("PROXYPROBE_TEST", "")
	c, err = LoadAPI()
	require.NoError(t, err)
	assert.Zero(t, c.CheckTTL(), "ignored outside a test environment")

	t.Setenv("PROXYPROBE_TEST", "0")
	c, err = LoadAPI()
	require.NoError(t, err)
	assert.Zero(t, c.CheckTTL())
}
