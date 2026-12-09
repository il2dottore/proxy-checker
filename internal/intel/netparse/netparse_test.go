package netparse

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPrefix(t *testing.T) {
	for in, want := range map[string]string{
		"1.2.3.4":             "1.2.3.4/32",
		"10.1.2.3/8":          "10.0.0.0/8",
		"::ffff:1.2.3.4":      "1.2.3.4/32",
		"::ffff:10.0.0.0/104": "10.0.0.0/8",
		"2600:1f00::/24":      "2600:1f00::/24",
	} {
		p, ok := Prefix(in)
		assert.True(t, ok, in)
		assert.Equal(t, want, p.String(), in)
	}
	for _, in := range []string{"", "x", "1.2.3/8", "fe80::1%eth0"} {
		_, ok := Prefix(in)
		assert.False(t, ok, in)
	}
}
