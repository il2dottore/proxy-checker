// Package dialer is the in-house, stdlib-only proxy dialer for HTTP, HTTPS,
// SOCKS4, SOCKS4a and SOCKS5 proxies (T2.4). It never imports
// golang.org/x/net/proxy and never uses http.Transport.Proxy.
package dialer

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"time"
)

// Scheme is the proxy protocol.
type Scheme uint8

// Supported schemes (T2.4).
const (
	HTTP Scheme = iota + 1
	HTTPS
	SOCKS4
	SOCKS4A
	SOCKS5
)

func (s Scheme) String() string {
	switch s {
	case HTTP:
		return "http"
	case HTTPS:
		return "https"
	case SOCKS4:
		return "socks4"
	case SOCKS4A:
		return "socks4a"
	case SOCKS5:
		return "socks5"
	}
	return "unknown"
}

// Proxy identifies one proxy. Set Addr when the proxy is an IP, else Host as
// "name:port".
type Proxy struct {
	Scheme   Scheme
	Addr     netip.AddrPort
	Host     string
	Username string
	Password string
}

// Options tune a dial (T2.4).
type Options struct {
	// ProxyTLS is the TLS config to an HTTPS proxy itself.
	ProxyTLS *tls.Config
	// NetDialer dials the proxy; its Control hook is the SSRF filter (P1, T2.3).
	NetDialer *net.Dialer
	// RemoteDNS sends hostnames to the proxy (SOCKS4a/5, CONNECT).
	RemoteDNS bool
}

// DefaultOptions returns RemoteDNS on and a zero net.Dialer.
func DefaultOptions() Options {
	return Options{RemoteDNS: true, NetDialer: &net.Dialer{}}
}

var errBadAddr = errors.New("dialer: bad destination address")

// DialContext opens a raw tunnel to addr ("host:port" or "[v6]:port")
// through p (T2.4). Every failure is a *Error. Every handshake step honours
// ctx's deadline and cancellation.
func DialContext(ctx context.Context, p Proxy, o Options, network, addr string) (net.Conn, error) {
	switch network {
	case "tcp", "tcp4", "tcp6":
	default:
		return nil, newErr(p, StageConnect, CodeUnsupportedAddress, errors.New("dialer: network must be tcp"))
	}
	host, port, err := splitAddr(addr)
	if err != nil {
		return nil, newErr(p, StageConnect, CodeUnsupportedAddress, err)
	}
	// T2.6: SOCKS4 has no IPv6 address type; refuse before dialling the proxy.
	if p.Scheme == SOCKS4 || p.Scheme == SOCKS4A {
		if a, err := netip.ParseAddr(host); err == nil && a.Unmap().Is6() {
			return nil, newErr(p, StageConnect, CodeUnsupportedAddress, errors.New("dialer: IPv6 destination via SOCKS4"))
		}
	}
	// RemoteDNS off: resolve here, keeping only the family the network asks
	// for (and only IPv4 for SOCKS4, T2.6). The per-scheme code then sees an
	// IP literal. Plain SOCKS4 cannot carry a hostname (T2.4 lists RemoteDNS
	// for SOCKS4a/5 and CONNECT only), so it always resolves locally.
	if _, err := netip.ParseAddr(host); err != nil && (!o.RemoteDNS || p.Scheme == SOCKS4) {
		keep := familyFilter(network, p.Scheme == SOCKS4 || p.Scheme == SOCKS4A)
		h, err := resolveFirst(ctx, o, host, keep)
		switch {
		case errors.Is(err, errNoAddress):
			return nil, newErr(p, StageConnect, CodeUnsupportedAddress, err)
		case err != nil:
			return nil, newErr(p, StageConnect, classify(ctx, err), err)
		}
		host = h
	}
	switch p.Scheme {
	case HTTP, HTTPS:
		return dialHTTP(ctx, p, o, host, port)
	case SOCKS4, SOCKS4A:
		return dialSOCKS4(ctx, p, o, host, port)
	case SOCKS5:
		return dialSOCKS5(ctx, p, o, host, port)
	}
	return nil, newErr(p, StageDial, CodeConnError, errors.New("dialer: unknown scheme"))
}

// familyFilter keeps addresses of the family network names (tcp4/tcp6);
// v4Only restricts to IPv4 whatever the network.
func familyFilter(network string, v4Only bool) func(netip.Addr) bool {
	return func(a netip.Addr) bool {
		switch {
		case v4Only || network == "tcp4":
			return a.Is4()
		case network == "tcp6":
			return a.Is6()
		}
		return true
	}
}

// splitAddr splits "host:port" and validates the port.
func splitAddr(addr string) (string, uint16, error) {
	host, ps, err := net.SplitHostPort(addr)
	if err != nil || host == "" || len(host) > 255 {
		return "", 0, errBadAddr
	}
	// The host goes verbatim into a CONNECT line or a SOCKS request: refuse
	// control characters and spaces (request splitting).
	for i := 0; i < len(host); i++ {
		if host[i] <= ' ' || host[i] == 0x7f {
			return "", 0, errBadAddr
		}
	}
	port, err := strconv.ParseUint(ps, 10, 16)
	if err != nil || port == 0 {
		return "", 0, errBadAddr
	}
	return host, uint16(port), nil
}

// aLongTimeAgo is a non-zero time in the past, used to interrupt blocked I/O.
var aLongTimeAgo = time.Unix(1, 0)

// guard ties conn's I/O to ctx (T2.4): the ctx deadline becomes the conn
// deadline, and cancellation sets a past deadline so blocked reads and writes
// return at once. release undoes both; it reports an error if ctx ended
// before release, in which case the handshake must be treated as failed even
// if every byte arrived.
func guard(ctx context.Context, conn net.Conn) (release func() error) {
	if d, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(d)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(aLongTimeAgo) })
	return func() error {
		if !stop() {
			// The AfterFunc ran (or is running): ctx is done.
			return ctx.Err()
		}
		return conn.SetDeadline(time.Time{})
	}
}

// proxyTarget is the address passed to the net.Dialer.
func proxyTarget(p Proxy) string {
	if p.Addr.IsValid() {
		return p.Addr.String()
	}
	return p.Host
}

// proxyHostname is the proxy's host without port, used as TLS SNI.
func proxyHostname(p Proxy) string {
	if p.Addr.IsValid() {
		return p.Addr.Addr().String()
	}
	h, _, err := net.SplitHostPort(p.Host)
	if err != nil {
		return p.Host
	}
	return h
}

// connectProxy dials the proxy over TCP and, for HTTPS proxies, runs the TLS
// handshake to the proxy itself. The proxy's certificate is not verified by
// default: the echo's certificate inside the tunnel is what matters (T2.4).
func connectProxy(ctx context.Context, p Proxy, o Options) (net.Conn, error) {
	nd := o.NetDialer
	if nd == nil {
		nd = &net.Dialer{}
	}
	conn, err := nd.DialContext(ctx, "tcp", proxyTarget(p))
	if err != nil {
		return nil, newErr(p, StageDial, classify(ctx, err), err)
	}
	if p.Scheme != HTTPS {
		return conn, nil
	}
	var cfg *tls.Config
	if o.ProxyTLS != nil {
		cfg = o.ProxyTLS.Clone()
	} else {
		cfg = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // T2.4: the proxy's cert is not what we verify.
	}
	if cfg.ServerName == "" {
		cfg.ServerName = proxyHostname(p)
	}
	tc := tls.Client(conn, cfg)
	release := guard(ctx, tc)
	err = tc.HandshakeContext(ctx)
	if rerr := release(); err == nil {
		err = rerr
	}
	if err != nil {
		_ = conn.Close()
		return nil, newErr(p, StageTLS, classify(ctx, err), err)
	}
	return tc, nil
}

// resolve looks host up locally (RemoteDNS off).
func resolve(ctx context.Context, o Options, host string) ([]netip.Addr, error) {
	r := net.DefaultResolver
	if o.NetDialer != nil && o.NetDialer.Resolver != nil {
		r = o.NetDialer.Resolver
	}
	addrs, err := r.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	for i := range addrs {
		addrs[i] = addrs[i].Unmap()
	}
	return addrs, nil
}

// handshake runs fn on conn under guard and closes conn on any failure.
// fn returns the stage and code of a failure; code "" means classify(err).
func handshake(ctx context.Context, p Proxy, conn net.Conn, fn func() (Stage, Code, error)) error {
	release := guard(ctx, conn)
	st, code, err := fn()
	rerr := release()
	if err == nil && rerr != nil {
		st, code, err = StageConnect, "", rerr
	}
	if err != nil {
		_ = conn.Close()
		var re *replyError
		if code == "" && errors.As(err, &re) {
			code = re.code
		}
		if code == "" {
			code = classify(ctx, err)
		}
		return newErr(p, st, code, err)
	}
	return nil
}

// replyError is a protocol-level failure read from a proxy reply; it carries
// its §4.3 code.
type replyError struct {
	code Code
	msg  string
}

func (e *replyError) Error() string { return "dialer: " + e.msg }
