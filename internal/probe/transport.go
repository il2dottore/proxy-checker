package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/netip"

	"proxyprobe/internal/dialer"
	"proxyprobe/internal/netguard"
	"proxyprobe/internal/parse"
)

// maxRedirects bounds the redirects a probe follows.
const maxRedirects = 3

// Env is what every probe shares: the destination filter and our echo.
type Env struct {
	Guard                         *netguard.Guard
	EchoURL, EchoURLV4, EchoURLV6 string
	EchoServerName                string         // optional SNI/Host override
	EchoRoots                     *x509.CertPool // system roots plus an optional extra CA
	UserAgent                     string

	// Acquire, when set, is called before every outbound probe and the
	// returned release after it, so a caller can bound concurrent probes.
	// Nil means no limit.
	Acquire func(ctx context.Context) (release func(), err error)

	// beforeProbe, when set, runs inside each probe goroutine just before the
	// probe itself; tests use it to make a probe panic.
	beforeProbe func()
}

// Target is the proxy to dial with an explicit scheme.
type Target struct {
	Proxy  parse.Proxy
	Scheme dialer.Scheme
}

// dialerProxy converts t to a dialer.Proxy.
func (t Target) dialerProxy() dialer.Proxy {
	p := dialer.Proxy{Scheme: t.Scheme, Username: t.Proxy.Username, Password: t.Proxy.Password}
	if a, err := netip.ParseAddr(t.Proxy.Host); err == nil {
		p.Addr = netip.AddrPortFrom(a.Unmap(), t.Proxy.Port)
	} else {
		p.Host = t.Proxy.HostPort()
	}
	return p
}

// NewClient builds the http.Client for one probe: one transport, no keep-alive,
// every connection tunnelled through t by the dialer. tlsCfg is the TLS config
// for the destination (nil for defaults); useHTTP2 offers ALPN h2.
func (e *Env) NewClient(t Target, useHTTP2 bool, tlsCfg *tls.Config) *http.Client {
	if tlsCfg == nil {
		tlsCfg = &tls.Config{}
	}
	p := t.dialerProxy()
	// ProxyTLS stays nil: an HTTPS proxy's own certificate is usually
	// self-signed and is not what we verify. The echo's certificate inside the
	// tunnel is, and that check decides TLS interception.
	opts := dialer.Options{NetDialer: e.Guard.Dialer(), RemoteDNS: true}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, p, opts, network, addr)
		},
		DisableKeepAlives: true,
		TLSClientConfig:   tlsCfg,
		ForceAttemptHTTP2: useHTTP2,
	}
	tr.Protocols = new(http.Protocols)
	tr.Protocols.SetHTTP1(true)
	tr.Protocols.SetHTTP2(useHTTP2)
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}
