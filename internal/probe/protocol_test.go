package probe

import (
	"context"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/dialer"
	"proxyprobe/internal/netguard"
)

func ctx5(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestProbeHTTPConnectOK(t *testing.T) {
	echo := newEcho(t, false)
	env := newEnv(t, echo)
	res := env.ProbeProtocol(ctx5(t), target(newConnectProxy(t), dialer.HTTP), false)
	require.True(t, res.OK, "%+v", res.Err)
	assert.Equal(t, "http", res.Protocol)
	assert.Equal(t, "127.0.0.1", res.ExitIP.String())
	assert.GreaterOrEqual(t, res.LatencyMs, 0)
	assert.Equal(t, "HTTP/1.1", res.HTTPVersion)
	assert.False(t, res.TLSIntercepted)
	assert.Nil(t, res.Err)
}

func TestProbeSOCKS(t *testing.T) {
	echo := newEcho(t, false)
	env := newEnv(t, echo)
	ap := newSocks5Proxy(t, "", "")
	res := env.ProbeProtocol(ctx5(t), target(ap, dialer.SOCKS5), false)
	require.True(t, res.OK, "%+v", res.Err)
	assert.Equal(t, "socks5", res.Protocol)

	auth := newSocks5Proxy(t, "u", "p")
	tg := target(auth, dialer.SOCKS5)
	res = env.ProbeProtocol(ctx5(t), tg, false)
	require.False(t, res.OK)
	assert.Equal(t, "auth_required", res.Err.Code)
	tg.Proxy.Username, tg.Proxy.Password = "u", "p"
	res = env.ProbeProtocol(ctx5(t), tg, false)
	assert.True(t, res.OK, "%+v", res.Err)
}

func TestProbeSOCKS4aSendsHostname(t *testing.T) {
	echo := newEcho(t, false)
	env := newEnv(t, echo)
	_, port, err := net.SplitHostPort(strings.TrimPrefix(echo.URL, "https://"))
	require.NoError(t, err)
	// The echo is reached by name; its certificate is valid for example.com.
	env.EchoURL = "https://localhost:" + port
	env.EchoServerName = "example.com"
	ap, hosts := newSocks4Proxy(t)
	res := env.ProbeProtocol(ctx5(t), target(ap, dialer.SOCKS4A), false)
	require.True(t, res.OK, "%+v", res.Err)
	assert.Equal(t, "socks4", res.Protocol)
	assert.True(t, res.SOCKS4a)
	assert.Equal(t, "localhost", <-hosts)
}

func TestProbeHTTPSProxy(t *testing.T) {
	// The proxy presents a self-signed certificate that no pool trusts; that
	// must not fail the probe, because only the echo's certificate counts.
	tg := target(newTLSConnectProxy(t, selfSignedCert(t)), dialer.HTTPS)

	res := newEnv(t, newEcho(t, false)).ProbeProtocol(ctx5(t), tg, false)
	require.True(t, res.OK, "%+v", res.Err)
	assert.Equal(t, "https", res.Protocol)
	assert.False(t, res.TLSIntercepted)

	// An echo certificate we do not trust inside the tunnel is interception.
	res = untrusted(t).ProbeProtocol(ctx5(t), tg, false)
	require.False(t, res.OK)
	assert.True(t, res.TLSIntercepted)
	assert.Equal(t, "protocol_mismatch", res.Err.Code)
}

func TestNewClientSetup(t *testing.T) {
	env := newEnv(t, newEcho(t, false))
	for _, h2 := range []bool{false, true} {
		cli := env.NewClient(target(netip.MustParseAddrPort("127.0.0.1:1"), dialer.HTTP), h2, nil)
		tr, ok := cli.Transport.(*http.Transport)
		require.True(t, ok)
		assert.True(t, tr.DisableKeepAlives)
		assert.Nil(t, tr.Proxy)
		require.NotNil(t, tr.DialContext)
		require.NotNil(t, tr.Protocols)
		assert.True(t, tr.Protocols.HTTP1())
		assert.Equal(t, h2, tr.Protocols.HTTP2())

		require.NotNil(t, cli.CheckRedirect)
		via := make([]*http.Request, 3)
		assert.NoError(t, cli.CheckRedirect(nil, via))
		assert.ErrorIs(t, cli.CheckRedirect(nil, make([]*http.Request, 4)), http.ErrUseLastResponse)
	}
}

func TestProbeH2(t *testing.T) {
	env := newEnv(t, newEcho(t, true))
	res := env.ProbeProtocol(ctx5(t), target(newConnectProxy(t), dialer.HTTP), true)
	require.True(t, res.OK, "%+v", res.Err)
	assert.Equal(t, "HTTP/2.0", res.HTTPVersion)
	assert.False(t, res.TLSIntercepted)
}

func TestProbeH2Downgrade(t *testing.T) {
	env := newEnv(t, newEcho(t, false))
	res := env.ProbeProtocol(ctx5(t), target(newConnectProxy(t), dialer.HTTP), true)
	require.True(t, res.OK, "%+v", res.Err)
	assert.Equal(t, "HTTP/1.1", res.HTTPVersion)
	assert.True(t, res.TLSIntercepted)
}

func untrusted(t *testing.T) *Env {
	env := newEnv(t, newEcho(t, false))
	env.EchoRoots = x509.NewCertPool()
	return env
}

func TestProbeUntrustedCert(t *testing.T) {
	res := untrusted(t).ProbeProtocol(ctx5(t), target(newConnectProxy(t), dialer.HTTP), false)
	require.False(t, res.OK)
	assert.Equal(t, "protocol_mismatch", res.Err.Code)
	assert.True(t, res.TLSIntercepted)
}

func garbageEnv(t *testing.T, body string, status int) *Env {
	echo := newEchoHandler(t, false, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	return newEnv(t, echo)
}

func garbageEnvs(t *testing.T) map[string]*Env {
	return map[string]*Env{
		"html":     garbageEnv(t, "<html>", 200),
		"badip":    garbageEnv(t, `{"ip":"nope"}`, 200),
		"non200":   garbageEnv(t, `{"ip":"1.2.3.4"}`, 500),
		"oversize": garbageEnv(t, `{"ip":"1.2.3.4","pad":"`+strings.Repeat("x", 2000)+`"}`, 200),
	}
}

func TestProbeEchoGarbage(t *testing.T) {
	px := newConnectProxy(t)
	for name, env := range garbageEnvs(t) {
		res := env.ProbeProtocol(ctx5(t), target(px, dialer.HTTP), false)
		require.False(t, res.OK, name)
		assert.Equal(t, "protocol_mismatch", res.Err.Code, name)
		assert.False(t, res.TLSIntercepted, name)
	}
}

func silentProxy(t *testing.T) Target {
	ap := startListener(t, func(c net.Conn) { _, _ = io.Copy(io.Discard, c) })
	return target(ap, dialer.HTTP)
}

func TestProbeTimeout(t *testing.T) {
	env := newEnv(t, newEcho(t, false))
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	res := env.ProbeProtocol(ctx, silentProxy(t), false)
	require.False(t, res.OK)
	assert.Equal(t, "timeout", res.Err.Code)
}

func TestProbeBlockedProxy(t *testing.T) {
	env := newEnv(t, newEcho(t, false))
	env.Guard = netguard.New(nil, nil, nil)
	res := env.ProbeProtocol(ctx5(t), target(newConnectProxy(t), dialer.HTTP), false)
	require.False(t, res.OK)
	assert.Equal(t, "conn_error", res.Err.Code)
}

var uiText = map[dialer.Code]string{
	dialer.CodeTimeout:            "Timeout expired",
	dialer.CodeConnRefused:        "Connection refused",
	dialer.CodeAuthRequired:       "Authorization required",
	dialer.CodeAuthFailed:         "Wrong credentials",
	dialer.CodeForbidden:          "Access denied",
	dialer.CodeProtocolMismatch:   "Protocol error",
	dialer.CodeUnsupportedAddress: "Address type not supported",
	dialer.CodeProxyRefused:       "Proxy refused the request",
	dialer.CodeConnError:          "Connection error",
}

func TestErrorTextSanitised(t *testing.T) {
	for code, text := range uiText {
		assert.Equal(t, ErrorInfo{Code: string(code), Text: text}, ErrorFor(code))
	}
	assert.Equal(t, "Connection error", ErrorFor("whatever").Text)
	assert.Equal(t, "conn_error", ErrorFor("whatever").Code)
}

func TestProbeErrorNoAddrs(t *testing.T) {
	px := newConnectProxy(t)
	var results []ProtocolResult
	for _, env := range garbageEnvs(t) {
		results = append(results, env.ProbeProtocol(ctx5(t), target(px, dialer.HTTP), false))
	}
	u := untrusted(t)
	results = append(results, u.ProbeProtocol(ctx5(t), target(px, dialer.HTTP), false))
	env := newEnv(t, newEcho(t, false))
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	results = append(results, env.ProbeProtocol(ctx, silentProxy(t), false))
	blocked := newEnv(t, newEcho(t, false))
	blocked.Guard = netguard.New(nil, nil, nil)
	results = append(results, blocked.ProbeProtocol(ctx5(t), target(px, dialer.HTTP), false))

	for _, r := range results {
		require.NotNil(t, r.Err)
		assert.NotContains(t, r.Err.Text, "127.0.0.1")
		assert.NotContains(t, r.Err.Text, "https://")
		assert.NotContains(t, r.Err.Text, strconv.Itoa(int(px.Port())))
		assert.NotContains(t, r.Err.Text, ":")
	}
	for _, e := range []*Env{u, env, blocked} {
		_, port, _ := net.SplitHostPort(strings.TrimPrefix(e.EchoURL, "https://"))
		for _, r := range results {
			assert.NotContains(t, r.Err.Text, port)
		}
	}
}

func TestClassify(t *testing.T) {
	bg := context.Background()
	assert.Equal(t, dialer.CodeAuthFailed, Classify(bg, &dialer.Error{Code: dialer.CodeAuthFailed}))
	assert.Equal(t, dialer.CodeProtocolMismatch, Classify(bg, x509.UnknownAuthorityError{}))
	assert.Equal(t, dialer.CodeProtocolMismatch, Classify(bg, x509.HostnameError{}))
	assert.Equal(t, dialer.CodeProtocolMismatch, Classify(bg, x509.CertificateInvalidError{}))
	assert.Equal(t, dialer.CodeConnError, Classify(bg, io.ErrClosedPipe))
	assert.Equal(t, dialer.CodeProtocolMismatch, Classify(bg, io.EOF))
}

func TestEchoViaAndServerName(t *testing.T) {
	echo := newEcho(t, false)
	env := newEnv(t, echo)
	ip, err := env.EchoVia(ctx5(t), target(newConnectProxy(t), dialer.HTTP), env.EchoURL, false)
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1", ip.String())

	// An SNI/Host override the certificate does not cover fails verification.
	env.EchoServerName = "not-the-echo.invalid"
	res := env.ProbeProtocol(ctx5(t), target(newConnectProxy(t), dialer.HTTP), false)
	require.False(t, res.OK)
	assert.True(t, res.TLSIntercepted)
}
