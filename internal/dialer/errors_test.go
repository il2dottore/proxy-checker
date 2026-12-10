package dialer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func refusedErr(t *testing.T) error {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())
	d := net.Dialer{Timeout: 5 * time.Second}
	_, err = d.Dial("tcp", addr)
	require.Error(t, err)
	return err
}

func TestClassify(t *testing.T) {
	expired, c1 := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer c1()
	cancelled, c2 := context.WithCancel(context.Background())
	c2()
	bg := context.Background()

	cases := []struct {
		name string
		ctx  context.Context
		err  error
		want Code
	}{
		{"ctx deadline", expired, context.DeadlineExceeded, CodeTimeout},
		{"os deadline", bg, os.ErrDeadlineExceeded, CodeTimeout},
		{"cancelled", cancelled, errors.New("anything"), CodeConnError},
		{"cancelled deadline err", cancelled, os.ErrDeadlineExceeded, CodeConnError},
		{"refused", bg, refusedErr(t), CodeConnRefused},
		{"eof", bg, io.EOF, CodeProtocolMismatch},
		{"unexpected eof", bg, io.ErrUnexpectedEOF, CodeProtocolMismatch},
		{"tls record header", bg, tls.RecordHeaderError{}, CodeProtocolMismatch},
		{"other", bg, errors.New("x"), CodeConnError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, Classify(tc.ctx, tc.err))
		})
	}
}

func TestErrorNoCredentials(t *testing.T) {
	p := Proxy{Username: "alice", Password: "p@ss:w0rd"}
	for _, sc := range []Scheme{HTTP, HTTPS, SOCKS4, SOCKS4A, SOCKS5} {
		for _, st := range []Stage{StageDial, StageTLS, StageGreeting, StageAuth, StageConnect} {
			p.Scheme = sc
			var err error = newErr(p, st, CodeAuthFailed, fmt.Errorf("wrap"))
			msg := err.Error()
			assert.NotContains(t, msg, "alice")
			assert.NotContains(t, msg, "p@ss:w0rd")
			assert.Equal(t, sc.String()+" "+string(st)+": auth_failed", msg)
			var de *Error
			assert.True(t, errors.As(err, &de))
		}
	}
}
