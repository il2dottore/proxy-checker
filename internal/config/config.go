// Package config loads process settings from environment variables only (T2.2).
package config

import "github.com/caarlos0/env/v11"

// Config holds the settings for every sub-command. P0 only needs the echo
// settings (T2.8).
type Config struct {
	// EchoAddr is the listen address of the echo service.
	EchoAddr string `env:"ECHO_ADDR" envDefault:":8080"`
	// EchoTrustedProxies lists the CIDRs whose X-Forwarded-For is believed
	// (T2.8: Caddy in front of echo).
	EchoTrustedProxies []string `env:"ECHO_TRUSTED_PROXIES" envSeparator:"," envDefault:"127.0.0.1/32,::1/128"`
}

// Load reads Config from the environment.
func Load() (Config, error) {
	var c Config
	if err := env.Parse(&c); err != nil {
		return Config{}, err
	}
	return c, nil
}
