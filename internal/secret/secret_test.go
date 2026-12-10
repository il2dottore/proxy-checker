package secret

import (
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func key(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i + 1)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func newBox(t *testing.T) *Box {
	t.Helper()
	b, err := New(key(32))
	require.NoError(t, err)
	return b
}

func TestBoxRoundTrip(t *testing.T) {
	b := newBox(t)
	got, err := b.Open(b.Seal([]byte("user:pass")))
	require.NoError(t, err)
	assert.Equal(t, []byte("user:pass"), got)
}

func TestBoxFreshNonce(t *testing.T) {
	b := newBox(t)
	assert.NotEqual(t, b.Seal([]byte("x")), b.Seal([]byte("x")))
}

func TestBoxTamper(t *testing.T) {
	b := newBox(t)
	raw, err := base64.StdEncoding.DecodeString(b.Seal([]byte("secret")))
	require.NoError(t, err)
	raw[len(raw)-1] ^= 1
	_, err = b.Open(base64.StdEncoding.EncodeToString(raw))
	assert.Error(t, err)
	_, err = b.Open("not base64!")
	assert.Error(t, err)
	_, err = b.Open("")
	assert.Error(t, err)
}

func TestBoxBadKey(t *testing.T) {
	_, err := New(key(16))
	assert.Error(t, err)
	_, err = New("%%%")
	assert.Error(t, err)
}

func TestMACLabelsDiffer(t *testing.T) {
	b := newBox(t)
	x := []byte("1.2.3.4")
	assert.NotEqual(t, b.MAC("dedupe", x), b.MAC("ip", x))
	assert.Equal(t, b.MAC("ip", x), b.MAC("ip", x))
}
