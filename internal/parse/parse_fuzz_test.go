package parse

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func FuzzExtract(f *testing.F) {
	for _, s := range []string{
		"1.2.3.4:80", "u:p@ss@1.2.3.4:80", "socks5h://[::ffff:1.2.3.4]:80",
		"1.2.3.4:80:user:pa:ss", "[fe80::1%eth0]:80", "\ufeffEXAMPLE.com:65535\r\n#x",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		r := Extract(s, 100)
		for _, v := range r.Valid {
			require.NotZero(t, v.Port)
			rt := Extract(v.HostPort(), 1)
			require.Len(t, rt.Valid, 1, "%q", v.HostPort())
			require.Equal(t, v.Host, rt.Valid[0].Host)
			require.Equal(t, v.Port, rt.Valid[0].Port)
		}
	})
}
