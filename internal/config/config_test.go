package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfigDefaults(t *testing.T) {
	t.Setenv("ECHO_ADDR", "")
	t.Setenv("ECHO_TRUSTED_PROXIES", "")
	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, ":8080", cfg.EchoAddr)
	assert.Equal(t, []string{"127.0.0.1/32", "::1/128"}, cfg.EchoTrustedProxies)
}

func TestConfigEnv(t *testing.T) {
	t.Setenv("ECHO_ADDR", ":9999")
	t.Setenv("ECHO_TRUSTED_PROXIES", "10.0.0.1/32,fd00::1/128")
	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, ":9999", cfg.EchoAddr)
	assert.Equal(t, []string{"10.0.0.1/32", "fd00::1/128"}, cfg.EchoTrustedProxies)
}
