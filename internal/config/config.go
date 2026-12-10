// Package config loads process settings from environment variables only.
package config

import (
	"time"

	"github.com/caarlos0/env/v11"
)

// Config holds the settings for every sub-command.
type Config struct {
	// EchoAddr is the listen address of the echo service.
	EchoAddr string `env:"ECHO_ADDR" envDefault:":8080"`
	// EchoTrustedProxies lists the CIDRs whose X-Forwarded-For is believed
	// (Caddy in front of echo). Unset or empty trusts nobody, so a client
	// talking to echo directly always gets its own address back.
	EchoTrustedProxies []string `env:"ECHO_TRUSTED_PROXIES" envSeparator:","`
}

// Load reads Config from the environment.
func Load() (Config, error) {
	var c Config
	if err := env.Parse(&c); err != nil {
		return Config{}, err
	}
	return c, nil
}

// Common holds the settings shared by the api and worker processes.
type Common struct {
	RedisURL string `env:"REDIS_URL" envDefault:"redis://localhost:6379/0"`
	// RedisCAFile is an extra root certificate for a rediss:// server whose
	// certificate comes from the operator's own CA.
	RedisCAFile string `env:"REDIS_CA_FILE"`
	DatabaseURL string `env:"DATABASE_URL,required,notEmpty"`
	// CredentialsKey is the base64 AES-256 key (32 bytes decoded) that
	// protects proxy credentials in Redis.
	CredentialsKey string `env:"CREDENTIALS_KEY,required,notEmpty"`
	// OwnPrefixes are the operator's own networks, never probed.
	OwnPrefixes []string `env:"SSRF_OWN_PREFIXES" envSeparator:","`
	// AllowPrefixes exempts networks from the SSRF block list; for test
	// networks only.
	AllowPrefixes []string `env:"SSRF_ALLOW_PREFIXES" envSeparator:","`
	DeniedPorts   []uint16 `env:"DENIED_PORTS" envSeparator:"," envDefault:"25"`
	UserAgent     string   `env:"USER_AGENT" envDefault:"ProxyProbe/0.1 (+abuse@example.invalid)"`
	MetricsAddr   string   `env:"METRICS_ADDR" envDefault:":9090"`
	// Test marks a test environment; it unlocks the test-only overrides.
	Test bool `env:"PROXYPROBE_TEST"`
	// CheckTTLOverride shortens how long a check lives. It is read only when
	// Test is set; see CheckTTL.
	CheckTTLOverride time.Duration `env:"CHECK_TTL_OVERRIDE"`
}

// CheckTTL returns the check lifetime override, or 0 for the default. The
// override applies only in a test environment (PROXYPROBE_TEST=1), so a stray
// variable in production changes nothing.
func (c Common) CheckTTL() time.Duration {
	if !c.Test {
		return 0
	}
	return c.CheckTTLOverride
}

// API holds the settings of the api process.
type API struct {
	Common
	Addr           string   `env:"API_ADDR" envDefault:":8081"`
	TrustedProxies []string `env:"API_TRUSTED_PROXIES" envSeparator:","`
	// Rate limits; 0 means unlimited.
	ChecksPerHour     int `env:"RATE_LIMIT_CHECKS_PER_HOUR"`
	ProxiesPerDay     int `env:"RATE_LIMIT_PROXIES_PER_DAY"`
	URLFetchesPerHour int `env:"RATE_LIMIT_URL_FETCHES_PER_HOUR"`
}

// Worker holds the settings of the worker process.
type Worker struct {
	Common
	MaxInflight         int           `env:"WORKER_MAX_INFLIGHT" envDefault:"5000"`
	MaxInflightPerCheck int           `env:"WORKER_MAX_INFLIGHT_PER_CHECK" envDefault:"5000"`
	ReclaimIdle         time.Duration `env:"WORKER_RECLAIM_IDLE" envDefault:"5m"`

	EchoURL   string `env:"ECHO_URL,required,notEmpty"`
	EchoURLV4 string `env:"ECHO_URL_V4,required,notEmpty"`
	EchoURLV6 string `env:"ECHO_URL_V6,required,notEmpty"`
	// EchoServerName overrides SNI and Host when the echo address is reached
	// by IP (test environments).
	EchoServerName string `env:"ECHO_SERVER_NAME"`
	// EchoCAFile is an optional extra root certificate for the echo service.
	EchoCAFile string `env:"ECHO_CA_FILE"`

	GeoCityPath      string `env:"GEOIP_CITY_PATH" envDefault:"/usr/share/GeoIP/GeoLite2-City.mmdb"`
	GeoASNPath       string `env:"GEOIP_ASN_PATH" envDefault:"/usr/share/GeoIP/GeoLite2-ASN.mmdb"`
	BlacklistSources string `env:"BLACKLIST_SOURCES" envDefault:"data/blacklists.yaml"`
	CloudSources     string `env:"CLOUD_SOURCES" envDefault:"data/cloud_ranges.yaml"`
	MobileASNs       string `env:"MOBILE_ASNS" envDefault:"data/mobile_asns.yaml"`
	HostingASNs      string `env:"HOSTING_ASNS" envDefault:"data/hosting_asns.yaml"`

	// ServiceProbesPerMinute limits probes per service across all nodes;
	// 0 means unlimited.
	ServiceProbesPerMinute int `env:"SERVICE_PROBES_PER_MINUTE"`
}

// LoadAPI reads the api settings from the environment.
func LoadAPI() (API, error) {
	var c API
	if err := env.Parse(&c); err != nil {
		return API{}, err
	}
	return c, nil
}

// LoadWorker reads the worker settings from the environment.
func LoadWorker() (Worker, error) {
	var c Worker
	if err := env.Parse(&c); err != nil {
		return Worker{}, err
	}
	return c, nil
}
