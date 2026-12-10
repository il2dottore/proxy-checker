package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedisOptions(t *testing.T) {
	o, err := redisOptions("redis://:pw@h:6379/0", "")
	require.NoError(t, err)
	assert.Nil(t, o.TLSConfig)

	o, err = redisOptions("rediss://:pw@h:6379/0", "")
	require.NoError(t, err)
	assert.NotNil(t, o.TLSConfig)

	_, err = redisOptions("redis://h:6379/0", "/x/ca.crt")
	assert.ErrorContains(t, err, "rediss://")

	bad := filepath.Join(t.TempDir(), "ca.crt")
	require.NoError(t, os.WriteFile(bad, []byte("not pem"), 0o600))
	_, err = redisOptions("rediss://:secret@h:6379/0", bad)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "secret")

	_, err = redisOptions("::bad::secret", "")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "secret")
}
