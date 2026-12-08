package dialer

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
)

// maxConnectHeader caps the CONNECT response header (T2.4).
const maxConnectHeader = 8192

var (
	errHeaderTooLarge = errors.New("dialer: CONNECT response header over 8 KiB")
	errBadStatusLine  = errors.New("dialer: malformed CONNECT status line")
	errNoAddress      = errors.New("dialer: destination has no usable address")
)

// destHost returns the host to put on the wire: the hostname itself with
// RemoteDNS, else the first locally resolved address (filtered by keep).
func destHost(ctx context.Context, o Options, host string, keep func(netip.Addr) bool) (string, error) {
	if _, err := netip.ParseAddr(host); err == nil || o.RemoteDNS {
		return host, nil
	}
	addrs, err := resolve(ctx, o, host)
	if err != nil {
		return "", err
	}
	for _, a := range addrs {
		if keep == nil || keep(a) {
			return a.String(), nil
		}
	}
	return "", errNoAddress
}

// dialHTTP tunnels through an HTTP or HTTPS proxy with CONNECT
// (RFC 9110 §9.3.6, T2.4).
func dialHTTP(ctx context.Context, p Proxy, o Options, host string, port uint16) (net.Conn, error) {
	h, err := destHost(ctx, o, host, nil)
	if err != nil {
		return nil, newErr(p, StageConnect, CodeConnError, err)
	}
	conn, err := connectProxy(ctx, p, o)
	if err != nil {
		return nil, err
	}
	target := net.JoinHostPort(h, strconv.Itoa(int(port)))
	var req bytes.Buffer
	req.WriteString("CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\n")
	if p.Username != "" {
		req.WriteString("Proxy-Authorization: Basic " +
			base64.StdEncoding.EncodeToString([]byte(p.Username+":"+p.Password)) + "\r\n")
	}
	req.WriteString("\r\n")

	br := bufio.NewReader(conn)
	err = handshake(ctx, p, conn, func() (Stage, Code, error) {
		if _, err := conn.Write(req.Bytes()); err != nil {
			return StageConnect, "", err
		}
		status, err := readConnectResponse(br)
		switch {
		case errors.Is(err, errHeaderTooLarge), errors.Is(err, errBadStatusLine):
			return StageConnect, CodeProtocolMismatch, err
		case err != nil:
			return StageConnect, "", err
		}
		return StageConnect, statusCode(status, p.Username != ""), statusErr(status)
	})
	if err != nil {
		return nil, err
	}
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

func statusErr(status int) error {
	if status >= 200 && status < 300 {
		return nil
	}
	return errors.New("dialer: CONNECT status " + strconv.Itoa(status))
}

// statusCode maps a non-2xx CONNECT status to a §4.3 code.
func statusCode(status int, withCreds bool) Code {
	switch {
	case status >= 200 && status < 300:
		return ""
	case status == 407 && withCreds:
		return CodeAuthFailed
	case status == 407:
		return CodeAuthRequired
	case status == 403:
		return CodeForbidden
	}
	return CodeProxyRefused
}

// readConnectResponse reads a CONNECT response header and returns its status
// code. It never reads more than maxConnectHeader bytes of header (T2.4) and
// fails on the status line before reading further. Bytes after the header
// stay in r.
func readConnectResponse(r *bufio.Reader) (int, error) {
	total := 0
	status := -1
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		total += len(chunk)
		if total > maxConnectHeader {
			return 0, errHeaderTooLarge
		}
		line = append(line, chunk...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			if errors.Is(err, io.EOF) && total > 0 {
				err = io.ErrUnexpectedEOF
			}
			return 0, err
		}
		line = bytes.TrimRight(line, "\r\n")
		if status < 0 {
			if status, err = parseStatusLine(line); err != nil {
				return 0, err
			}
		} else if len(line) == 0 {
			return status, nil
		}
		line = line[:0]
	}
}

// parseStatusLine parses "HTTP/1.x SSS[ reason]".
func parseStatusLine(l []byte) (int, error) {
	if len(l) < 12 || !bytes.HasPrefix(l, []byte("HTTP/1.")) || l[8] != ' ' ||
		(len(l) > 12 && l[12] != ' ') {
		return 0, errBadStatusLine
	}
	code := 0
	for _, c := range l[9:12] {
		if c < '0' || c > '9' {
			return 0, errBadStatusLine
		}
		code = code*10 + int(c-'0')
	}
	if code < 100 {
		return 0, errBadStatusLine
	}
	return code, nil
}

// bufferedConn serves bytes the proxy sent after the CONNECT header before
// reading from the connection again (T2.4).
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) {
	if b.r.Buffered() > 0 {
		return b.r.Read(p)
	}
	return b.Conn.Read(p)
}
