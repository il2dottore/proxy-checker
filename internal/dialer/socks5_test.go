package dialer

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// step is one expected request and the reply the fake sends to it.
type step struct{ expect, reply []byte }

// s5proxy returns a SOCKS5 Proxy backed by a fake that runs steps in order
// and reports nil, or the first mismatch, on res. After the last step it
// drains until closed.
func s5proxy(t *testing.T, user, pass string, steps ...step) (Proxy, <-chan error) {
	t.Helper()
	res := make(chan error, 1)
	ap := fakeProxy(t, func(c net.Conn) {
		for i, s := range steps {
			buf := make([]byte, len(s.expect))
			_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
			n, err := io.ReadFull(c, buf)
			if err != nil || !bytes.Equal(buf, s.expect) {
				res <- fmt.Errorf("step %d: got % x (err %w), want % x", i, buf[:n], err, s.expect)
				return
			}
			if s.reply != nil {
				_, _ = c.Write(s.reply)
			}
		}
		res <- nil
		_ = c.SetReadDeadline(time.Time{})
		_, _ = io.Copy(io.Discard, c)
	})
	return Proxy{Scheme: SOCKS5, Addr: ap, Username: user, Password: pass}, res
}

func requireSteps(t *testing.T, res <-chan error) {
	t.Helper()
	select {
	case err := <-res:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("fake did not finish its steps")
	}
}

func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

var (
	greetNoAuth = []byte{0x05, 0x01, 0x00}
	greetAuth   = []byte{0x05, 0x02, 0x00, 0x02}
	connV4      = []byte{0x05, 0x01, 0x00, 0x01, 0x5D, 0xB8, 0xD8, 0x22, 0x01, 0xBB}
	repOK       = []byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}
)

const dstV4 = "93.184.216.34:443"

func TestSOCKS5NoAuthIPv4(t *testing.T) {
	p, res := s5proxy(t, "", "", step{greetNoAuth, []byte{0x05, 0x00}}, step{connV4, repOK})
	c, err := DialContext(testCtx(t), p, DefaultOptions(), "tcp", dstV4)
	require.NoError(t, err)
	defer c.Close()
	requireSteps(t, res)
}

func TestSOCKS5Auth(t *testing.T) {
	p, res := s5proxy(t, "bob", "pass",
		step{greetAuth, []byte{0x05, 0x02}},
		step{[]byte{0x01, 0x03, 0x62, 0x6F, 0x62, 0x04, 0x70, 0x61, 0x73, 0x73}, []byte{0x01, 0x00}},
		step{connV4, repOK})
	c, err := DialContext(testCtx(t), p, DefaultOptions(), "tcp", dstV4)
	require.NoError(t, err)
	defer c.Close()
	requireSteps(t, res)
}

func TestSOCKS5AuthOfferedNoAuthChosen(t *testing.T) {
	p, res := s5proxy(t, "bob", "pass", step{greetAuth, []byte{0x05, 0x00}}, step{connV4, repOK})
	c, err := DialContext(testCtx(t), p, DefaultOptions(), "tcp", dstV4)
	require.NoError(t, err)
	defer c.Close()
	requireSteps(t, res)
}

func TestSOCKS5Domain(t *testing.T) {
	req := cat([]byte{0x05, 0x01, 0x00, 0x03, 0x0B}, []byte("example.com"), []byte{0x00, 0x50})
	p, res := s5proxy(t, "", "", step{greetNoAuth, []byte{0x05, 0x00}}, step{req, repOK})
	c, err := DialContext(testCtx(t), p, DefaultOptions(), "tcp", "example.com:80")
	require.NoError(t, err)
	defer c.Close()
	requireSteps(t, res)
}

func TestSOCKS5LocalDNS(t *testing.T) {
	req := []byte{0x05, 0x01, 0x00, 0x01, 0x7F, 0x00, 0x00, 0x01, 0x00, 0x50}
	p, res := s5proxy(t, "", "", step{greetNoAuth, []byte{0x05, 0x00}}, step{req, repOK})
	o := DefaultOptions()
	o.RemoteDNS = false
	c, err := DialContext(testCtx(t), p, o, "tcp4", "localhost:80")
	require.NoError(t, err)
	defer c.Close()
	requireSteps(t, res)
}

func TestSOCKS5IPv6(t *testing.T) {
	addr := []byte{0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x01}
	req := cat([]byte{0x05, 0x01, 0x00, 0x04}, addr, []byte{0x01, 0xBB})
	p, res := s5proxy(t, "", "", step{greetNoAuth, []byte{0x05, 0x00}}, step{req, repOK})
	c, err := DialContext(testCtx(t), p, DefaultOptions(), "tcp", "[2001:db8::1]:443")
	require.NoError(t, err)
	defer c.Close()
	requireSteps(t, res)
}

func TestSOCKS5ReplyATYPs(t *testing.T) {
	cases := map[string][]byte{
		"domain": cat([]byte{0x05, 0x00, 0x00, 0x03, 0x04}, []byte("abcd"), []byte{0x00, 0x50}),
		"ipv6":   cat([]byte{0x05, 0x00, 0x00, 0x04}, make([]byte, 16), []byte{0x00, 0x50}),
		"ipv4":   repOK,
	}
	for name, rep := range cases {
		t.Run(name, func(t *testing.T) {
			p, _ := s5proxy(t, "", "", step{greetNoAuth, []byte{0x05, 0x00}}, step{connV4, cat(rep, []byte("HELLO"))})
			c, err := DialContext(testCtx(t), p, DefaultOptions(), "tcp", dstV4)
			require.NoError(t, err)
			defer c.Close()
			buf := make([]byte, 5)
			_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
			_, err = io.ReadFull(c, buf)
			require.NoError(t, err)
			require.Equal(t, "HELLO", string(buf))
		})
	}
}

func TestSOCKS5Errors(t *testing.T) {
	rep := func(code byte) []byte { return []byte{0x05, code, 0x00, 0x01, 0, 0, 0, 0, 0, 0} }
	authReq := []byte{0x01, 0x03, 0x62, 0x6F, 0x62, 0x04, 0x70, 0x61, 0x73, 0x73}
	type tc struct {
		name  string
		user  string
		steps []step
		stage Stage
		want  Code
	}
	cases := []tc{
		{"bad greeting version", "", []step{{greetNoAuth, []byte{0x04, 0x00}}}, StageGreeting, CodeProtocolMismatch},
		{"http reply to greeting", "", []step{{greetNoAuth, []byte("HTTP/1.1 400 Bad Request\r\n\r\n")}}, StageGreeting, CodeProtocolMismatch},
		{"FF no creds", "", []step{{greetNoAuth, []byte{0x05, 0xFF}}}, StageGreeting, CodeAuthRequired},
		{"FF with creds", "bob", []step{{greetAuth, []byte{0x05, 0xFF}}}, StageGreeting, CodeAuthFailed},
		{"02 not offered", "", []step{{greetNoAuth, []byte{0x05, 0x02}}}, StageGreeting, CodeAuthRequired},
		{"unknown method", "", []step{{greetNoAuth, []byte{0x05, 0x01}}}, StageGreeting, CodeProtocolMismatch},
		{"auth rejected", "bob", []step{{greetAuth, []byte{0x05, 0x02}}, {authReq, []byte{0x01, 0x01}}}, StageAuth, CodeAuthFailed},
		{"rep 02", "", []step{{greetNoAuth, []byte{0x05, 0x00}}, {connV4, rep(0x02)}}, StageConnect, CodeForbidden},
		{"rep 08", "", []step{{greetNoAuth, []byte{0x05, 0x00}}, {connV4, rep(0x08)}}, StageConnect, CodeUnsupportedAddress},
		{"rep 09", "", []step{{greetNoAuth, []byte{0x05, 0x00}}, {connV4, rep(0x09)}}, StageConnect, CodeProtocolMismatch},
		{"rep bad version", "", []step{{greetNoAuth, []byte{0x05, 0x00}}, {connV4, []byte{0x04, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}}}, StageConnect, CodeProtocolMismatch},
		{"rep bad atyp", "", []step{{greetNoAuth, []byte{0x05, 0x00}}, {connV4, []byte{0x05, 0x00, 0x00, 0x07, 0, 0, 0, 0, 0, 0}}}, StageConnect, CodeProtocolMismatch},
	}
	for _, code := range []byte{0x01, 0x03, 0x04, 0x05, 0x06, 0x07} {
		cases = append(cases, tc{fmt.Sprintf("rep %02x", code), "", []step{{greetNoAuth, []byte{0x05, 0x00}}, {connV4, rep(code)}}, StageConnect, CodeProxyRefused})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, _ := s5proxy(t, c.user, "pass", c.steps...)
			_, err := DialContext(testCtx(t), p, DefaultOptions(), "tcp", dstV4)
			requireCode(t, err, c.stage, c.want)
		})
	}
}

func TestSOCKS5GreetingEOF(t *testing.T) {
	ap := fakeProxy(t, func(c net.Conn) {
		buf := make([]byte, 3)
		_, _ = io.ReadFull(c, buf)
	})
	_, err := DialContext(testCtx(t), Proxy{Scheme: SOCKS5, Addr: ap}, DefaultOptions(), "tcp", dstV4)
	requireCode(t, err, StageGreeting, CodeProtocolMismatch)
}

func TestSOCKS5LongUsername(t *testing.T) {
	for _, up := range [][2]string{{strings.Repeat("u", 256), "pass"}, {"bob", strings.Repeat("p", 256)}} {
		ap, n := fakeProxyCount(t, func(c net.Conn) { _, _ = io.Copy(io.Discard, c) })
		_, err := DialContext(testCtx(t), Proxy{Scheme: SOCKS5, Addr: ap, Username: up[0], Password: up[1]}, DefaultOptions(), "tcp", dstV4)
		requireCode(t, err, StageAuth, CodeAuthFailed)
		time.Sleep(50 * time.Millisecond)
		require.Equal(t, int32(0), n.Load())
	}
}

func TestSOCKS5Cancel(t *testing.T) {
	assertCancelReturnsFast(t, SOCKS5, "")
	assertCancelReturnsFast(t, SOCKS5, "bob")
}

func TestSOCKS5CancelAfterGreeting(t *testing.T) {
	p, _ := s5proxy(t, "", "", step{greetNoAuth, []byte{0x05, 0x00}}, step{connV4, nil})
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	_, err := DialContext(ctx, p, DefaultOptions(), "tcp", dstV4)
	requireCode(t, err, StageConnect, CodeConnError)
	require.Less(t, time.Since(start), 400*time.Millisecond)
}
