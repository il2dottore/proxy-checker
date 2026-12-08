package dialer

import (
	"bytes"
	"testing"
	"time"
)

func FuzzReadSOCKS5Reply(f *testing.F) {
	f.Add([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{0x05, 0x00, 0x00, 0x03, 0x04, 'a', 'b', 'c', 'd', 0x00, 0x50})
	f.Add(append([]byte{0x05, 0x00, 0x00, 0x04}, make([]byte, 18)...))
	f.Add([]byte{0x05, 0x02, 0x00, 0x01})
	f.Add([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = readSOCKS5Reply(bytes.NewReader(data))
		}()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("readSOCKS5Reply hung")
		}
	})
}
