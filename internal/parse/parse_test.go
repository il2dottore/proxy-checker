package parse

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractFormats(t *testing.T) {
	type want struct {
		host, user, pass string
		port             uint16
	}
	shapes := []struct {
		name string
		line func(scheme string) string
		want want
	}{
		{"host:port", func(s string) string { return pre(s) + "1.2.3.4:80" }, want{"1.2.3.4", "", "", 80}},
		{"user:pass@host:port", func(s string) string { return pre(s) + "bob:pw@1.2.3.4:80" }, want{"1.2.3.4", "bob", "pw", 80}},
		{"host:port:user:pass", func(s string) string { return pre(s) + "1.2.3.4:80:bob:pw" }, want{"1.2.3.4", "bob", "pw", 80}},
		{"ipv6", func(s string) string { return pre(s) + "[2001:db8::1]:8080" }, want{"2001:db8::1", "", "", 8080}},
		{"ipv6 auth", func(s string) string { return pre(s) + "bob:pw@[2001:DB8::1]:8080" }, want{"2001:db8::1", "bob", "pw", 8080}},
		{"mapped", func(s string) string { return pre(s) + "[::ffff:1.2.3.4]:80" }, want{"1.2.3.4", "", "", 80}},
		{"domain", func(s string) string { return pre(s) + "EXAMPLE.com:80" }, want{"example.com", "", "", 80}},
	}
	schemes := map[string]string{
		"": "", "http": "http", "https": "https", "socks4": "socks4",
		"socks4a": "socks4a", "socks5": "socks5", "socks5h": "socks5", "HTTP": "http",
	}
	for _, sh := range shapes {
		for in, out := range schemes {
			t.Run(sh.name+"/"+in, func(t *testing.T) {
				r := Extract(sh.line(in), 100)
				require.Len(t, r.Valid, 1, "bad=%v", r.Bad)
				p := r.Valid[0]
				assert.Equal(t, out, p.Scheme)
				assert.Equal(t, sh.want.host, p.Host)
				assert.Equal(t, sh.want.port, p.Port)
				assert.Equal(t, sh.want.user, p.Username)
				assert.Equal(t, sh.want.pass, p.Password)
			})
		}
	}
}

func pre(s string) string {
	if s == "" {
		return ""
	}
	return s + "://"
}

func TestHostPort(t *testing.T) {
	assert.Equal(t, "1.2.3.4:80", Proxy{Host: "1.2.3.4", Port: 80}.HostPort())
	assert.Equal(t, "[2001:db8::1]:80", Proxy{Host: "2001:db8::1", Port: 80}.HostPort())
	assert.Equal(t, "example.com:80", Proxy{Host: "example.com", Port: 80}.HostPort())
	assert.True(t, Proxy{Username: "a"}.HasAuth())
	assert.False(t, Proxy{}.HasAuth())
}

func TestExtractBad(t *testing.T) {
	bad := []string{
		"2001:db8::1:8080", "[fe80::1%eth0]:80", "1.2.3.4:0", "1.2.3.4:70000",
		"ftp://1.2.3.4:21", "junk", "[1.2.3.4]:80", "a..b:80", "999.1.1.1:80",
		strings.Repeat("a", 64) + ".com:80",
		strings.Repeat("a.", 130) + "com:80",
		"1.2.3.4:80:user", "1.2.3.4 :80",
	}
	text := strings.Join(bad, "\n") + "\n# comment\n\n   \n"
	r := Extract(text, 100)
	assert.Empty(t, r.Valid)
	assert.Equal(t, bad, r.Bad)
	assert.Zero(t, r.Skipped)
}

func TestExtractTricky(t *testing.T) {
	r := Extract("u:p@ss@1.2.3.4:80", 10)
	require.Len(t, r.Valid, 1, "bad=%v", r.Bad)
	assert.Equal(t, "u", r.Valid[0].Username)
	assert.Equal(t, "p@ss", r.Valid[0].Password)

	r = Extract("1.2.3.4:80:user:pa:ss", 10)
	require.Len(t, r.Valid, 1, "bad=%v", r.Bad)
	assert.Equal(t, "user", r.Valid[0].Username)
	assert.Equal(t, "pa:ss", r.Valid[0].Password)

	r = Extract("\ufeff1.2.3.4:80\r", 10)
	require.Len(t, r.Valid, 1, "bad=%v", r.Bad)
	assert.Equal(t, "1.2.3.4", r.Valid[0].Host)

	r = Extract("1.2.3.4:80\r\n\ufeff5.6.7.8:80\r\n", 10)
	assert.Len(t, r.Valid, 2)
}

func TestExtractDedupe(t *testing.T) {
	assert.Len(t, Extract("1.2.3.4:80\n1.2.3.4:80", 10).Valid, 1)
	assert.Len(t, Extract("HTTP://1.2.3.4:80\nhttp://1.2.3.4:80", 10).Valid, 1)
	assert.Len(t, Extract("1.2.3.4:80\nhttp://1.2.3.4:80", 10).Valid, 2)
	r := Extract("1.2.3.4:80\n1.2.3.4:80", 10)
	assert.Empty(t, r.Bad)
}

func TestExtractLimit(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 30005; i++ {
		fmt.Fprintf(&b, "10.%d.%d.%d:80\n", i>>16&255, i>>8&255, i&255)
	}
	r := Extract(b.String(), MaxProxies)
	assert.Len(t, r.Valid, 30000)
	assert.Equal(t, 5, r.Skipped)
}

func TestLogValueNoCreds(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(slog.NewTextHandler(&buf, nil))
	l.Info("probe", "proxy", Proxy{Scheme: "socks5", Host: "1.2.3.4", Port: 80, Username: "alice", Password: "s3cr3t"})
	out := buf.String()
	assert.NotContains(t, out, "alice")
	assert.NotContains(t, out, "s3cr3t")
	assert.Contains(t, out, "1.2.3.4:80")
}
