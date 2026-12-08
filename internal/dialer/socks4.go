package dialer

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
)

// dialSOCKS4 tunnels through a SOCKS4 or SOCKS4a proxy (T2.4). An IPv4
// destination uses the SOCKS4 form; a hostname reaches here only for SOCKS4A
// with RemoteDNS and uses the 4a form (DSTIP 0.0.0.1 + hostname). Scheme
// SOCKS4 hostnames are resolved to IPv4 in DialContext.
func dialSOCKS4(ctx context.Context, p Proxy, o Options, host string, port uint16) (net.Conn, error) {
	if strings.IndexByte(p.Username, 0) >= 0 {
		return nil, newErr(p, StageConnect, CodeAuthFailed, errors.New("dialer: NUL in SOCKS4 user ID"))
	}
	req := make([]byte, 0, 9+len(p.Username)+len(host)+1)
	req = append(req, 0x04, 0x01)
	req = binary.BigEndian.AppendUint16(req, port)

	var ip4 [4]byte
	var hostname string
	if a, err := netip.ParseAddr(host); err == nil {
		ip4 = a.Unmap().As4() // IPv6 refused in DialContext; local DNS resolved there
	} else {
		hostname = host // SOCKS4A + RemoteDNS: 4a form
		ip4 = [4]byte{0, 0, 0, 1}
	}
	req = append(req, ip4[:]...)
	req = append(req, p.Username...)
	req = append(req, 0)
	if hostname != "" {
		req = append(req, hostname...)
		req = append(req, 0)
	}

	conn, err := connectProxy(ctx, p, o)
	if err != nil {
		return nil, err
	}
	err = handshake(ctx, p, conn, func() (Stage, Code, error) {
		if _, err := conn.Write(req); err != nil {
			return StageConnect, "", err
		}
		return StageConnect, "", readSOCKS4Reply(conn)
	})
	if err != nil {
		return nil, err
	}
	return conn, nil
}

// readSOCKS4Reply reads exactly the 8-byte SOCKS4 reply.
func readSOCKS4Reply(r io.Reader) error {
	var b [8]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return err
	}
	if b[0] != 0x00 && b[0] != 0x04 {
		return &replyError{CodeProtocolMismatch, "not a SOCKS4 reply"}
	}
	switch b[1] {
	case 0x5A:
		return nil
	case 0x5B, 0x5C:
		return &replyError{CodeProxyRefused, "SOCKS4 request rejected"}
	case 0x5D:
		return &replyError{CodeAuthFailed, "SOCKS4 user ID rejected"}
	}
	return &replyError{CodeProtocolMismatch, "unknown SOCKS4 reply code"}
}
