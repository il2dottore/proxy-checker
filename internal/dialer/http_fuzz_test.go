package dialer

import (
	"bufio"
	"bytes"
	"testing"
	"time"
)

func FuzzReadConnectResponse(f *testing.F) {
	for _, s := range []string{
		ok200,
		"HTTP/1.1 200 OK\r\n\r\nHELLO",
		"HTTP/1.1 407 Proxy Authentication Required\r\nProxy-Authenticate: Basic\r\n\r\n",
		"HTTP/1.1 403 Forbidden\r\n\r\n",
		"HTTP/1.1 502 Bad Gateway\r\n\r\n",
		"SSH-2.0-OpenSSH\r\n",
		"",
		"HTTP/1.0 200\n\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = readConnectResponse(bufio.NewReader(bytes.NewReader(data)))
		}()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("readConnectResponse hung")
		}
	})
}
