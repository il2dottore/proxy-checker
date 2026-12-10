package probe

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"time"

	"proxyprobe/internal/dialer"
)

// echoReadCap bounds the echo response body.
const echoReadCap = 1 << 10

// ProtocolResult is the outcome of probing one protocol against the echo.
type ProtocolResult struct {
	Protocol    string // http | https | socks4 | socks5
	SOCKS4a     bool
	OK          bool
	LatencyMs   int
	HTTPVersion string
	ExitIP      netip.Addr
	Err         *ErrorInfo
	// TLSIntercepted is set when the echo's certificate failed verification,
	// or HTTP/2 was offered and the echo still negotiated HTTP/1.1.
	TLSIntercepted bool
}

// errBadEcho marks an echo answer that is not {"ip": <address>} with status 200.
var errBadEcho = &dialer.Error{Code: dialer.CodeProtocolMismatch, Err: errors.New("probe: unexpected echo answer")}

// echoTLS is the TLS config for talking to the echo.
func (e *Env) echoTLS() *tls.Config {
	return &tls.Config{RootCAs: e.EchoRoots, ServerName: e.EchoServerName}
}

// echoGet GETs url through t and decodes the echo's answer. proto is set
// whenever a response arrived, so callers can read the HTTP version.
func (e *Env) echoGet(ctx context.Context, t Target, url string, useHTTP2 bool) (proto string, ip netip.Addr, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", netip.Addr{}, err
	}
	if e.EchoServerName != "" {
		req.Host = e.EchoServerName
	}
	if e.UserAgent != "" {
		req.Header.Set("User-Agent", e.UserAgent)
	}
	cli := e.NewClient(t, useHTTP2, e.echoTLS())
	defer cli.CloseIdleConnections()
	resp, err := cli.Do(req)
	if err != nil {
		return "", netip.Addr{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	proto = resp.Proto
	if resp.StatusCode != http.StatusOK {
		return proto, netip.Addr{}, errBadEcho
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, echoReadCap))
	if err != nil {
		return proto, netip.Addr{}, err
	}
	var v struct {
		IP string `json:"ip"`
	}
	if json.Unmarshal(body, &v) != nil {
		return proto, netip.Addr{}, errBadEcho
	}
	ip, perr := netip.ParseAddr(v.IP)
	if perr != nil {
		return proto, netip.Addr{}, errBadEcho
	}
	return proto, ip.Unmap(), nil
}

// ProbeProtocol GETs the echo through t and reports the outcome. The latency
// is the wall time of the whole request. Only a code and its fixed text are
// reported on failure.
func (e *Env) ProbeProtocol(ctx context.Context, t Target, useHTTP2 bool) ProtocolResult {
	res := ProtocolResult{Protocol: t.Scheme.String()}
	if t.Scheme == dialer.SOCKS4A {
		res.Protocol, res.SOCKS4a = "socks4", true
	}
	start := time.Now()
	proto, ip, err := e.echoGet(ctx, t, e.EchoURL, useHTTP2)
	res.LatencyMs = int(time.Since(start) / time.Millisecond)
	res.HTTPVersion = proto
	if useHTTP2 && proto == "HTTP/1.1" {
		res.TLSIntercepted = true
	}
	if err != nil {
		// Only the echo's certificate counts; a failed proxy hop is a *dialer.Error.
		var de *dialer.Error
		if !errors.As(err, &de) && isCertError(err) {
			res.TLSIntercepted = true
		}
		info := ErrorFor(Classify(ctx, err))
		res.Err = &info
		return res
	}
	res.OK, res.ExitIP = true, ip
	return res
}

// EchoVia GETs url through t and returns the exit address the echo saw. It is
// not timed. The returned error is for classification only (see Classify);
// never show it to a user.
func (e *Env) EchoVia(ctx context.Context, t Target, url string, useHTTP2 bool) (netip.Addr, error) {
	_, ip, err := e.echoGet(ctx, t, url, useHTTP2)
	return ip, err
}
