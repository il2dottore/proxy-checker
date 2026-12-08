package dialer

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fakeProxy starts a loopback listener whose script runs once per accepted
// connection (T5: in-process fake servers). The connection is closed when the
// script returns.
func fakeProxy(t *testing.T, script func(c net.Conn)) netip.AddrPort {
	t.Helper()
	ap, _ := fakeProxyCount(t, script)
	return ap
}

// fakeProxyCount is fakeProxy plus a counter of accepted connections.
func fakeProxyCount(t *testing.T, script func(c net.Conn)) (netip.AddrPort, *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	var n atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			go func() {
				defer func() { _ = c.Close() }()
				script(c)
			}()
		}
	}()
	return netip.MustParseAddrPort(ln.Addr().String()), &n
}

// silent reads and discards until the peer closes, then reports the read
// error on done.
func silent(done chan<- error) func(c net.Conn) {
	return func(c net.Conn) {
		buf := make([]byte, 4096)
		for {
			if _, err := c.Read(buf); err != nil {
				done <- err
				return
			}
		}
	}
}

// requireCode asserts err is a *Error with the given stage and code.
func requireCode(t *testing.T, err error, st Stage, code Code) {
	t.Helper()
	require.Error(t, err)
	var de *Error
	require.True(t, errors.As(err, &de), "not a *dialer.Error: %v", err)
	require.Equal(t, code, de.Code, "code (err %v, inner %v)", de, de.Err)
	if st != "" {
		require.Equal(t, st, de.Stage, "stage (err %v, inner %v)", de, de.Err)
	}
}

// testCtx returns a ctx with a generous timeout.
func testCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// assertCancelReturnsFast checks Review Focus 5 for one scheme: a silent
// proxy, ctx cancelled 100 ms in, DialContext returns ≤ 300 ms after the
// cancel with conn_error, and the proxy side sees its connection closed.
func assertCancelReturnsFast(t *testing.T, scheme Scheme, user string) {
	t.Helper()
	done := make(chan error, 1)
	ap := fakeProxy(t, silent(done))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var cancelledAt atomic.Int64
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancelledAt.Store(time.Now().UnixNano())
		cancel()
	}()
	_, err := DialContext(ctx, Proxy{Scheme: scheme, Addr: ap, Username: user, Password: "pw"}, DefaultOptions(), "tcp", "93.184.216.34:443")
	elapsed := time.Since(time.Unix(0, cancelledAt.Load()))
	requireCode(t, err, "", CodeConnError)
	require.Less(t, elapsed, 300*time.Millisecond)
	select {
	case rerr := <-done:
		require.Error(t, rerr)
	case <-time.After(2 * time.Second):
		t.Fatal("fake proxy never saw the connection close")
	}
}
