package netguard_test

import (
	"context"
	"net"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/dialer"
	"proxyprobe/internal/netguard"
)

func ownPrefixes() []netip.Prefix {
	return []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}
}

func TestAllowedTable(t *testing.T) {
	g := netguard.New(ownPrefixes(), nil, []uint16{25})

	blocked := []string{
		// IPv4 deny list.
		"0.0.0.1:80", "10.1.2.3:80", "100.64.0.1:80", "127.0.0.1:80",
		"169.254.1.1:80", "172.16.0.1:80", "192.0.0.1:80", "192.0.2.1:80",
		"192.168.1.1:80", "198.18.0.1:80", "198.51.100.1:80", "203.0.113.1:80",
		"224.0.0.1:80", "240.0.0.1:80",
		// IPv6 deny list.
		"[::]:80", "[::1]:80", "[64:ff9b::1]:80", "[100::1]:80",
		"[2001:db8::1]:80", "[fc00::1]:80", "[fe80::1]:80", "[ff00::1]:80",
		// Mapped and translated forms of private IPv4.
		"[::ffff:10.0.0.1]:80", "[64:ff9b::a00:1]:80",
		// Own prefix and denied port.
		"203.0.113.0:80", "8.8.8.8:25",
	}
	for _, s := range blocked {
		assert.False(t, g.Allowed(netip.MustParseAddrPort(s)), "%s must be blocked", s)
	}

	allowed := []string{"8.8.8.8:80", "[2606:4700::1111]:443"}
	for _, s := range allowed {
		assert.True(t, g.Allowed(netip.MustParseAddrPort(s)), "%s must be allowed", s)
	}
}

func TestAllowOverride(t *testing.T) {
	g := netguard.New(nil, []netip.Prefix{netip.MustParsePrefix("172.31.72.0/24")}, nil)
	assert.True(t, g.Allowed(netip.MustParseAddrPort("172.31.72.20:8080")))
	assert.False(t, g.Allowed(netip.MustParseAddrPort("10.0.0.1:80")))
}

func TestControlRefusesUnparsable(t *testing.T) {
	g := netguard.New(nil, nil, nil)
	assert.ErrorIs(t, g.Control("tcp", "not-an-address", nil), netguard.ErrBlocked)
	assert.NoError(t, g.Control("tcp", "8.8.8.8:80", nil))
	assert.ErrorIs(t, g.Control("tcp", "127.0.0.1:80", nil), netguard.ErrBlocked)
}

// fakeDNS answers every A query with 127.0.0.1 and every AAAA query with
// fe80::1 over UDP on loopback.
func fakeDNS(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if resp := buildReply(buf[:n]); resp != nil {
				_, _ = pc.WriteTo(resp, from)
			}
		}
	}()
	return pc.LocalAddr().String()
}

func buildReply(q []byte) []byte {
	if len(q) < 12 {
		return nil
	}
	i := 12
	for i < len(q) && q[i] != 0 {
		i += int(q[i]) + 1
	}
	end := i + 5 // root label, qtype, qclass
	if end > len(q) {
		return nil
	}
	qtype := uint16(q[i+1])<<8 | uint16(q[i+2])
	var rdata []byte
	switch qtype {
	case 1:
		rdata = net.ParseIP("127.0.0.1").To4()
	case 28:
		rdata = net.ParseIP("fe80::1").To16()
	}
	resp := append([]byte{}, q[:end]...)
	resp[2], resp[3] = 0x81, 0x80 // response, recursion desired and available
	resp[4], resp[5] = 0, 1       // one question
	resp[6], resp[7] = 0, 0
	resp[8], resp[9], resp[10], resp[11] = 0, 0, 0, 0
	if rdata != nil {
		resp[7] = 1
		resp = append(resp, 0xc0, 0x0c, byte(qtype>>8), byte(qtype), 0, 1, 0, 0, 0, 60,
			0, byte(len(rdata)))
		resp = append(resp, rdata...)
	}
	return resp
}

func TestDialerBlocksResolvedName(t *testing.T) {
	dnsAddr := fakeDNS(t)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	var accepted atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	d := netguard.New(nil, nil, nil).Dialer()
	d.Resolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var nd net.Dialer
			return nd.DialContext(ctx, "udp", dnsAddr)
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort("evil.test", strconv.Itoa(port)))
	if conn != nil {
		_ = conn.Close()
	}
	require.ErrorIs(t, err, netguard.ErrBlocked)

	time.Sleep(100 * time.Millisecond)
	assert.Zero(t, accepted.Load(), "loopback listener must not see a connection")
}

func TestDialerViaDialer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	var accepted atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = c.Close()
		}
	}()

	p := dialer.Proxy{Scheme: dialer.SOCKS5, Addr: netip.MustParseAddrPort(ln.Addr().String())}
	o := dialer.Options{NetDialer: netguard.New(nil, nil, nil).Dialer(), RemoteDNS: true}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := dialer.DialContext(ctx, p, o, "tcp", "8.8.8.8:80")
	if conn != nil {
		_ = conn.Close()
	}
	var de *dialer.Error
	require.ErrorAs(t, err, &de)
	assert.Equal(t, dialer.StageDial, de.Stage)
	assert.Equal(t, dialer.CodeConnError, de.Code)
	assert.Zero(t, accepted.Load())
}
