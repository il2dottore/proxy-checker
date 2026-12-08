package dialer

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
)

// SOCKS5 constants (RFC 1928, RFC 1929).
const (
	socks5Version  = 0x05
	methodNoAuth   = 0x00
	methodUserPass = 0x02
	methodNone     = 0xFF
	atypIPv4       = 0x01
	atypDomain     = 0x03
	atypIPv6       = 0x04
)

// dialSOCKS5 tunnels through a SOCKS5 proxy: greeting, optional RFC 1929
// user/pass auth, then CONNECT with ATYP 1, 3 or 4 (T2.4).
func dialSOCKS5(ctx context.Context, p Proxy, o Options, host string, port uint16) (net.Conn, error) {
	withCreds := p.Username != "" // same rule as Proxy-Authorization in http.go
	if len(p.Username) > 255 || len(p.Password) > 255 {
		return nil, newErr(p, StageAuth, CodeAuthFailed, errors.New("dialer: SOCKS5 username or password over 255 bytes"))
	}
	req, err := socks5Request(ctx, o, host, port)
	if err != nil {
		code := CodeConnError
		if errors.Is(err, errNoAddress) {
			code = CodeUnsupportedAddress
		}
		return nil, newErr(p, StageConnect, code, err)
	}

	conn, err := connectProxy(ctx, p, o)
	if err != nil {
		return nil, err
	}
	err = handshake(ctx, p, conn, func() (Stage, Code, error) {
		greet := []byte{socks5Version, 0x01, methodNoAuth}
		if withCreds {
			greet = []byte{socks5Version, 0x02, methodNoAuth, methodUserPass}
		}
		if _, err := conn.Write(greet); err != nil {
			return StageGreeting, "", err
		}
		var sel [2]byte
		if _, err := io.ReadFull(conn, sel[:]); err != nil {
			return StageGreeting, "", err
		}
		if sel[0] != socks5Version {
			return StageGreeting, CodeProtocolMismatch, errors.New("dialer: not a SOCKS5 server")
		}
		switch {
		case sel[1] == methodNoAuth:
		case sel[1] == methodUserPass && withCreds:
			if err := socks5Auth(conn, p); err != nil {
				return StageAuth, "", err
			}
		case sel[1] == methodUserPass, sel[1] == methodNone && !withCreds:
			return StageGreeting, CodeAuthRequired, errors.New("dialer: SOCKS5 server requires auth")
		case sel[1] == methodNone:
			return StageGreeting, CodeAuthFailed, errors.New("dialer: SOCKS5 server accepts none of our methods")
		default:
			return StageGreeting, CodeProtocolMismatch, errors.New("dialer: SOCKS5 server chose a method we did not offer")
		}
		if _, err := conn.Write(req); err != nil {
			return StageConnect, "", err
		}
		return StageConnect, "", readSOCKS5Reply(conn)
	})
	if err != nil {
		return nil, err
	}
	return conn, nil
}

// socks5Request builds the CONNECT request.
func socks5Request(ctx context.Context, o Options, host string, port uint16) ([]byte, error) {
	req := []byte{socks5Version, 0x01, 0x00}
	h, err := destHost(ctx, o, host, nil)
	if err != nil {
		return nil, err
	}
	if a, err := netip.ParseAddr(h); err == nil {
		a = a.Unmap()
		if a.Is4() {
			b := a.As4()
			req = append(append(req, atypIPv4), b[:]...)
		} else {
			b := a.As16()
			req = append(append(req, atypIPv6), b[:]...)
		}
	} else {
		req = append(req, atypDomain, byte(len(h))) //nolint:gosec // len ≤ 255 checked in DialContext
		req = append(req, h...)
	}
	return binary.BigEndian.AppendUint16(req, port), nil
}

// socks5Auth runs RFC 1929 username/password auth. Every failure is
// auth_failed except I/O errors, which are classified.
func socks5Auth(conn net.Conn, p Proxy) error {
	msg := make([]byte, 0, 3+len(p.Username)+len(p.Password))
	msg = append(msg, 0x01, byte(len(p.Username))) //nolint:gosec // ≤ 255 checked in dialSOCKS5
	msg = append(msg, p.Username...)
	msg = append(msg, byte(len(p.Password))) //nolint:gosec // ≤ 255 checked in dialSOCKS5
	msg = append(msg, p.Password...)
	if _, err := conn.Write(msg); err != nil {
		return err
	}
	var rep [2]byte
	if _, err := io.ReadFull(conn, rep[:]); err != nil {
		return err
	}
	if rep[1] != 0x00 {
		return &replyError{CodeAuthFailed, "SOCKS5 credentials rejected"}
	}
	return nil
}

// readSOCKS5Reply reads the CONNECT reply. On success it consumes the whole
// BND address, so the next byte read is tunnel data.
func readSOCKS5Reply(r io.Reader) error {
	var h [4]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return err
	}
	if h[0] != socks5Version {
		return &replyError{CodeProtocolMismatch, "not a SOCKS5 reply"}
	}
	switch h[1] {
	case 0x00:
	case 0x02:
		return &replyError{CodeForbidden, "SOCKS5 connection not allowed by ruleset"}
	case 0x08:
		return &replyError{CodeUnsupportedAddress, "SOCKS5 address type not supported"}
	case 0x01, 0x03, 0x04, 0x05, 0x06, 0x07:
		return &replyError{CodeProxyRefused, "SOCKS5 request failed"}
	default:
		return &replyError{CodeProtocolMismatch, "unknown SOCKS5 reply code"}
	}
	var n int
	switch h[3] {
	case atypIPv4:
		n = 4 + 2
	case atypIPv6:
		n = 16 + 2
	case atypDomain:
		var l [1]byte
		if _, err := io.ReadFull(r, l[:]); err != nil {
			return err
		}
		n = int(l[0]) + 2
	default:
		return &replyError{CodeProtocolMismatch, "unknown SOCKS5 address type"}
	}
	var buf [255 + 2]byte
	_, err := io.ReadFull(r, buf[:n])
	return err
}
