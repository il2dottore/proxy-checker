//go:build integration

// Integration tests against real proxies in testenv/compose.yaml.
// They run in the tester container; addresses come from env vars.
package dialer

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMain waits until every testenv listener accepts connections and
// Caddy has written its root CA, so services that start slowly do not
// make tests fail with conn_refused.
func TestMain(m *testing.M) {
	if os.Getenv("ECHO_V4") != "" {
		if err := waitForTestenv(90 * time.Second); err != nil {
			fmt.Fprintln(os.Stderr, "testenv not ready:", err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

func waitForTestenv(limit time.Duration) error {
	// Every proxy is reached over IPv4; gost, echo and caddy over IPv6 too.
	ports := map[string][]uint16{
		"ECHO_V4":       {8080},
		"ECHO_V6":       {8080},
		"CADDY_V6":      {443},
		"GOST_V4":       {8080, 8081, 8443, 1080, 1081, 1082},
		"GOST_V6":       {8080, 8443, 1081},
		"THREEPROXY_V4": {3128, 1080},
		"TINYPROXY_V4":  {8888},
		"DANTE_V4":      {1080},
		"MITM_V4":       {8080},
		"BLACKHOLE_V4":  {9000},
	}
	var targets []string
	for key, ps := range ports {
		if a := os.Getenv(key); a != "" {
			for _, p := range ps {
				targets = append(targets, net.JoinHostPort(a, strconv.Itoa(int(p))))
			}
		}
	}
	deadline := time.Now().Add(limit)
	for _, addr := range targets {
		for {
			c, err := net.DialTimeout("tcp", addr, time.Second)
			if err == nil {
				c.Close()
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("%s: %w", addr, err)
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	for {
		if _, err := os.Stat(caddyRootCA); err == nil {
			return nil
		} else if time.Now().After(deadline) {
			return err
		}
		time.Sleep(250 * time.Millisecond)
	}
}

const caddyRootCA = "/caddy/caddy/pki/authorities/local/root.crt"

func envAddr(t *testing.T, key string) netip.Addr {
	t.Helper()
	v := os.Getenv(key)
	if v == "" {
		t.Skipf("%s not set: run inside testenv", key)
	}
	return netip.MustParseAddr(v)
}

func ap(a netip.Addr, port uint16) netip.AddrPort { return netip.AddrPortFrom(a, port) }

func itCtx(t *testing.T, d time.Duration) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

// echoIP sends GET / to the echo through conn and returns {"ip"}.
func echoIP(t *testing.T, conn net.Conn) string {
	t.Helper()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	_, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: echo\r\nConnection: close\r\n\r\n")
	require.NoError(t, err)
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var body struct{ IP string }
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	return body.IP
}

type proxyCase struct {
	name       string
	scheme     Scheme
	v4, v6     netip.Addr
	port       uint16
	user, pass string
}

func proxyCases(t *testing.T) []proxyCase {
	gost4, gost6 := envAddr(t, "GOST_V4"), envAddr(t, "GOST_V6")
	tp4, tp6 := envAddr(t, "THREEPROXY_V4"), envAddr(t, "THREEPROXY_V6")
	tiny4, tiny6 := envAddr(t, "TINYPROXY_V4"), envAddr(t, "TINYPROXY_V6")
	d4, d6 := envAddr(t, "DANTE_V4"), envAddr(t, "DANTE_V6")
	m4, m6 := envAddr(t, "MITM_V4"), envAddr(t, "MITM_V6")
	return []proxyCase{
		{"gost-http", HTTP, gost4, gost6, 8080, "", ""},
		{"gost-http-auth", HTTP, gost4, gost6, 8081, "tester", "s3cret"},
		{"gost-https", HTTPS, gost4, gost6, 8443, "", ""},
		{"gost-socks4", SOCKS4, gost4, gost6, 1080, "", ""},
		{"gost-socks4a", SOCKS4A, gost4, gost6, 1080, "", ""},
		{"gost-socks5", SOCKS5, gost4, gost6, 1081, "", ""},
		{"gost-socks5-auth", SOCKS5, gost4, gost6, 1082, "tester", "s3cret"},
		{"3proxy-http", HTTP, tp4, tp6, 3128, "", ""},
		{"3proxy-socks5", SOCKS5, tp4, tp6, 1080, "", ""},
		{"tinyproxy-http", HTTP, tiny4, tiny6, 8888, "", ""},
		{"dante-socks5", SOCKS5, d4, d6, 1080, "", ""},
		{"mitmproxy-http", HTTP, m4, m6, 8080, "", ""},
	}
}

func TestIntegrationMatrix(t *testing.T) {
	echo4, echo6 := envAddr(t, "ECHO_V4"), envAddr(t, "ECHO_V6")
	for _, pc := range proxyCases(t) {
		for _, fam := range []struct {
			name string
			dst  netip.Addr
			want netip.Addr
		}{{"v4", echo4, pc.v4}, {"v6", echo6, pc.v6}} {
			t.Run(pc.name+"/"+fam.name, func(t *testing.T) {
				p := Proxy{Scheme: pc.scheme, Addr: ap(pc.v4, pc.port), Username: pc.user, Password: pc.pass}
				dst := netip.AddrPortFrom(fam.dst, 8080).String()
				conn, err := DialContext(itCtx(t, 10*time.Second), p, DefaultOptions(), "tcp", dst)
				if (pc.scheme == SOCKS4 || pc.scheme == SOCKS4A) && fam.dst.Is6() {
					requireCode(t, err, StageConnect, CodeUnsupportedAddress)
					return
				}
				require.NoError(t, err)
				defer conn.Close()
				assert.Equal(t, fam.want.String(), echoIP(t, conn))
			})
		}
	}
}

// TestIntegrationSOCKS4aHostname sends the hostname "echo" to gost, which
// resolves it through Docker DNS (either family may win).
func TestIntegrationSOCKS4aHostname(t *testing.T) {
	gost4, gost6 := envAddr(t, "GOST_V4"), envAddr(t, "GOST_V6")
	for _, sc := range []Scheme{SOCKS4, SOCKS4A} {
		t.Run(sc.String(), func(t *testing.T) {
			conn, err := DialContext(itCtx(t, 10*time.Second), Proxy{Scheme: sc, Addr: ap(gost4, 1080)}, DefaultOptions(), "tcp", "echo:8080")
			require.NoError(t, err)
			defer conn.Close()
			ip := echoIP(t, conn)
			if ip != gost6.String() {
				assert.Equal(t, gost4.String(), ip)
			}
		})
	}
}

func TestIntegrationAuth(t *testing.T) {
	gost4 := envAddr(t, "GOST_V4")
	dst := netip.AddrPortFrom(envAddr(t, "ECHO_V4"), 8080).String()
	for _, c := range []struct {
		scheme     Scheme
		port       uint16
		user, pass string
		want       Code
	}{
		{HTTP, 8081, "tester", "s3cret", ""},
		{HTTP, 8081, "", "", CodeAuthRequired},
		{HTTP, 8081, "tester", "wrong", CodeAuthFailed},
		{SOCKS5, 1082, "tester", "s3cret", ""},
		{SOCKS5, 1082, "", "", CodeAuthRequired},
		{SOCKS5, 1082, "tester", "wrong", CodeAuthFailed},
	} {
		t.Run(fmt.Sprintf("%s-%d-%q-%s", c.scheme, c.port, c.user, c.want), func(t *testing.T) {
			conn, err := DialContext(itCtx(t, 10*time.Second), Proxy{Scheme: c.scheme, Addr: ap(gost4, c.port), Username: c.user, Password: c.pass}, DefaultOptions(), "tcp", dst)
			if c.want == "" {
				require.NoError(t, err)
				conn.Close()
				return
			}
			requireCode(t, err, "", c.want)
			var de *Error
			require.ErrorAs(t, err, &de)
			assert.NotContains(t, err.Error(), "s3cret")
			assert.NotContains(t, err.Error(), "wrong")
		})
	}
}

func TestIntegrationProxyOverIPv6(t *testing.T) {
	gost6 := envAddr(t, "GOST_V6")
	for _, c := range []struct {
		scheme Scheme
		port   uint16
	}{{SOCKS5, 1081}, {HTTP, 8080}, {HTTPS, 8443}} {
		t.Run(c.scheme.String(), func(t *testing.T) {
			dst := netip.AddrPortFrom(envAddr(t, "ECHO_V6"), 8080).String()
			conn, err := DialContext(itCtx(t, 10*time.Second), Proxy{Scheme: c.scheme, Addr: ap(gost6, c.port)}, DefaultOptions(), "tcp", dst)
			require.NoError(t, err)
			defer conn.Close()
			assert.Equal(t, gost6.String(), echoIP(t, conn))
		})
	}
}

func TestIntegrationH2Echo(t *testing.T) {
	gost4, gost6 := envAddr(t, "GOST_V4"), envAddr(t, "GOST_V6")
	caddy6 := envAddr(t, "CADDY_V6")
	pem, err := os.ReadFile(caddyRootCA)
	require.NoError(t, err)
	roots := x509.NewCertPool()
	require.True(t, roots.AppendCertsFromPEM(pem))

	p := Proxy{Scheme: SOCKS5, Addr: ap(gost4, 1081)}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return DialContext(ctx, p, DefaultOptions(), network, net.JoinHostPort(caddy6.String(), strconv.Itoa(443)))
		},
		TLSClientConfig:   &tls.Config{ServerName: "echo.test", RootCAs: roots},
		ForceAttemptHTTP2: true,
		DisableKeepAlives: true,
	}
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(itCtx(t, 15*time.Second), http.MethodGet, "https://echo.test/", nil)
	require.NoError(t, err)
	resp, err := (&http.Client{Transport: tr}).Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, 2, resp.ProtoMajor)
	var body struct{ IP string }
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Equal(t, gost6.String(), body.IP)
}

func TestIntegrationErrors(t *testing.T) {
	bh := envAddr(t, "BLACKHOLE_V4")
	echo4 := envAddr(t, "ECHO_V4")
	m4 := envAddr(t, "MITM_V4")
	dst := netip.AddrPortFrom(echo4, 8080).String()

	t.Run("blackhole-timeout", func(t *testing.T) {
		start := time.Now()
		_, err := DialContext(itCtx(t, 2*time.Second), Proxy{Scheme: SOCKS5, Addr: ap(bh, 9000)}, DefaultOptions(), "tcp", dst)
		requireCode(t, err, StageGreeting, CodeTimeout)
		assert.Less(t, time.Since(start), 3*time.Second)
	})
	t.Run("refused", func(t *testing.T) {
		_, err := DialContext(itCtx(t, 5*time.Second), Proxy{Scheme: SOCKS5, Addr: ap(bh, 9001)}, DefaultOptions(), "tcp", dst)
		requireCode(t, err, StageDial, CodeConnRefused)
	})
	t.Run("http-server-as-socks5", func(t *testing.T) {
		_, err := DialContext(itCtx(t, 15*time.Second), Proxy{Scheme: SOCKS5, Addr: ap(echo4, 8080)}, DefaultOptions(), "tcp", dst)
		requireCode(t, err, StageGreeting, CodeProtocolMismatch)
	})
	t.Run("mitmproxy-connect", func(t *testing.T) {
		conn, err := DialContext(itCtx(t, 10*time.Second), Proxy{Scheme: HTTP, Addr: ap(m4, 8080)}, DefaultOptions(), "tcp", dst)
		require.NoError(t, err)
		conn.Close()
	})
}
