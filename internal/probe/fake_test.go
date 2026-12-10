package probe

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"proxyprobe/internal/dialer"
	"proxyprobe/internal/netguard"
	"proxyprobe/internal/parse"
)

// newEcho starts a TLS echo answering {"ip": <client ip>}; h2 selects whether
// it negotiates HTTP/2 or speaks HTTP/1.1 only.
func newEcho(t *testing.T, h2 bool) *httptest.Server {
	t.Helper()
	return newEchoHandler(t, h2, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"ip": host})
	}))
}

// newEchoHandler starts a TLS server around h.
func newEchoHandler(t *testing.T, h2 bool, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	srv.EnableHTTP2 = h2
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// loopbackGuard allows the loopback ranges the fixtures listen on.
func loopbackGuard() *netguard.Guard {
	return netguard.New(nil, []netip.Prefix{
		netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128"),
	}, nil)
}

// newEnv returns an Env whose roots trust echo's certificate.
func newEnv(t *testing.T, echo *httptest.Server) *Env {
	t.Helper()
	pool := x509.NewCertPool()
	pool.AddCert(echo.Certificate())
	return &Env{Guard: loopbackGuard(), EchoURL: echo.URL, EchoRoots: pool, UserAgent: "probe-test"}
}

// startListener serves handle for every accepted connection.
func startListener(t *testing.T, handle func(c net.Conn)) netip.AddrPort {
	t.Helper()
	return startListenerTLS(t, nil, handle)
}

// startListenerTLS is startListener, wrapping connections in TLS when cfg is set.
func startListenerTLS(t *testing.T, cfg *tls.Config, handle func(c net.Conn)) netip.AddrPort {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	if cfg != nil {
		ln = tls.NewListener(ln, cfg)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				handle(c)
			}()
		}
	}()
	return netip.MustParseAddrPort(ln.Addr().String())
}

// pipe copies both ways between a and b until either side ends.
func pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	<-done
}

// newConnectProxy starts an HTTP CONNECT proxy.
func newConnectProxy(t *testing.T) netip.AddrPort {
	t.Helper()
	return startListener(t, connectHandler)
}

// newTLSConnectProxy starts an HTTPS proxy (CONNECT inside TLS) presenting cert.
// selfSignedCert returns a fresh self-signed certificate for 127.0.0.1 that no
// root pool trusts, like most real HTTPS proxies present.
func selfSignedCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "self-signed-proxy"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func newTLSConnectProxy(t *testing.T, cert tls.Certificate) netip.AddrPort {
	t.Helper()
	return startListenerTLS(t, &tls.Config{Certificates: []tls.Certificate{cert}}, connectHandler)
}

func connectHandler(c net.Conn) {
	{
		req, err := http.ReadRequest(bufio.NewReader(c))
		if err != nil || req.Method != http.MethodConnect {
			return
		}
		up, err := net.Dial("tcp", req.Host)
		if err != nil {
			_, _ = io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
			return
		}
		defer func() { _ = up.Close() }()
		_, _ = io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
		pipe(c, up)
	}
}

// newSocks5Proxy starts a SOCKS5 proxy; with user != "" it demands RFC 1929
// username/password authentication.
func newSocks5Proxy(t *testing.T, user, pass string) netip.AddrPort {
	t.Helper()
	return startListener(t, func(c net.Conn) {
		hdr := make([]byte, 2)
		if _, err := io.ReadFull(c, hdr); err != nil || hdr[0] != 5 {
			return
		}
		if _, err := io.ReadFull(c, make([]byte, hdr[1])); err != nil {
			return
		}
		if user == "" {
			_, _ = c.Write([]byte{5, 0})
		} else {
			_, _ = c.Write([]byte{5, 2})
			b := make([]byte, 2)
			if _, err := io.ReadFull(c, b); err != nil {
				return
			}
			u := make([]byte, b[1])
			if _, err := io.ReadFull(c, u); err != nil {
				return
			}
			pl := make([]byte, 1)
			if _, err := io.ReadFull(c, pl); err != nil {
				return
			}
			p := make([]byte, pl[0])
			if _, err := io.ReadFull(c, p); err != nil {
				return
			}
			if string(u) != user || string(p) != pass {
				_, _ = c.Write([]byte{1, 1})
				return
			}
			_, _ = c.Write([]byte{1, 0})
		}
		req := make([]byte, 4)
		if _, err := io.ReadFull(c, req); err != nil || req[1] != 1 {
			return
		}
		var host string
		switch req[3] {
		case 1:
			b := make([]byte, 4)
			_, _ = io.ReadFull(c, b)
			host = net.IP(b).String()
		case 4:
			b := make([]byte, 16)
			_, _ = io.ReadFull(c, b)
			host = net.IP(b).String()
		case 3:
			l := make([]byte, 1)
			_, _ = io.ReadFull(c, l)
			b := make([]byte, l[0])
			_, _ = io.ReadFull(c, b)
			host = string(b)
		default:
			return
		}
		pb := make([]byte, 2)
		if _, err := io.ReadFull(c, pb); err != nil {
			return
		}
		up, err := net.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(pb)))))
		if err != nil {
			_, _ = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
			return
		}
		defer func() { _ = up.Close() }()
		_, _ = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
		pipe(c, up)
	})
}

// target builds a Target for a proxy listening on ap.
func target(ap netip.AddrPort, scheme dialer.Scheme) Target {
	return Target{
		Proxy:  parse.Proxy{Host: ap.Addr().String(), Port: ap.Port()},
		Scheme: scheme,
	}
}

// newSocks4Proxy starts a SOCKS4/4a proxy. Every request's hostname (empty for
// a plain SOCKS4 request) is sent on the returned channel.
func newSocks4Proxy(t *testing.T) (netip.AddrPort, <-chan string) {
	t.Helper()
	hosts := make(chan string, 8)
	readZ := func(r *bufio.Reader) (string, error) {
		s, err := r.ReadString(0)
		return strings.TrimSuffix(s, "\x00"), err
	}
	ap := startListener(t, func(c net.Conn) {
		br := bufio.NewReader(c)
		h := make([]byte, 8)
		if _, err := io.ReadFull(br, h); err != nil || h[0] != 4 || h[1] != 1 {
			return
		}
		if _, err := readZ(br); err != nil {
			return
		}
		port := binary.BigEndian.Uint16(h[2:4])
		var host, name string
		if h[4] == 0 && h[5] == 0 && h[6] == 0 && h[7] != 0 {
			n, err := readZ(br)
			if err != nil {
				return
			}
			host, name = n, n
		} else {
			host = net.IP(h[4:8]).String()
		}
		hosts <- name
		up, err := net.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(int(port))))
		if err != nil {
			_, _ = c.Write([]byte{0, 0x5b, 0, 0, 0, 0, 0, 0})
			return
		}
		defer func() { _ = up.Close() }()
		_, _ = c.Write([]byte{0, 0x5a, 0, 0, 0, 0, 0, 0})
		pipe(c, up)
	})
	return ap, hosts
}
